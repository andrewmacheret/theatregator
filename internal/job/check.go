package job

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/andrewmacheret/theatregator/internal/page"
	"github.com/andrewmacheret/theatregator/internal/reader"
	"github.com/andrewmacheret/theatregator/internal/shows"
)

const (
	goneRuns     = 2  // runs a title must be missing before its show is hidden
	unknownAfter = 4  // days without its pages before a show's sold-out status is unknown
	keepOver     = 30 // days to remember a show after it ends, so it isn't added again
	badDays      = 3  // days a page can fail before we say so
	minLines     = 3  // a page with fewer didn't really load
)

// fetched is one page of this run.
type fetched struct {
	Doc     *page.Doc
	Missing bool // the site says the page doesn't exist
	Err     string
}

// clock is the time of a run, in the forms the checks compare.
type clock struct {
	Time  time.Time
	Today string // "2026-12-24"
	Now   string // "2026-12-24T12:00"
}

func newClock(t time.Time) clock {
	return clock{t, t.Format(time.DateOnly), t.Format("2006-01-02T15:04")}
}

func (c clock) daysAgo(n int) string { return c.Time.AddDate(0, 0, -n).Format(time.DateOnly) }

// checker compares one group's pages with the last run.
type checker struct {
	clock
	pages    map[string]fetched
	problems map[string]string
	log      func(string, ...any)
}

func hidden(s *shows.Show) bool { return s.Gone >= goneRuns || s.Cancelled }

// groupURLs lists the pages to read for a group: where it lists its shows, then its shows' own pages.
func groupURLs(g *shows.Group, gs *GroupState, today string) []string {
	urls := slices.Clone(g.Pages)
	for _, s := range gs.Shows {
		if !s.Over(today) && !s.Cancelled {
			urls = append(urls, s.SourceURLs...)
		}
	}
	slices.Sort(urls)
	return slices.Compact(urls)
}

// check updates a group's shows from its pages, and returns the pages with news that needs reading.
func (c *checker) check(g *shows.Group, gs *GroupState) []change {
	if g.Events != "" {
		c.readEvents(g, gs)
		return nil
	}
	gs.Shows = slices.DeleteFunc(gs.Shows, func(s *shows.Show) bool {
		return s.Over(c.daysAgo(keepOver)) || s.Last() == "" && s.Gone > keepOver
	})
	urls := groupURLs(g, gs, c.Today)
	maps.DeleteFunc(gs.Pages, func(u string, _ *PageState) bool { return !slices.Contains(urls, u) })
	saved := map[uint32]bool{}
	for _, p := range gs.Pages {
		for _, k := range p.Keys {
			saved[k] = true
		}
	}

	slots := map[string][]reader.Slot{}
	var changes []change
	for _, u := range urls {
		p := gs.Pages[u]
		if p == nil {
			p = &PageState{}
			gs.Pages[u] = p
		}
		listing := slices.Contains(g.Pages, u)
		ls := c.load(u, p, listing, listing && replaced(u, gs, c.pages, c.Time.Year()))
		if ls == nil {
			continue
		}
		slots[u] = reader.Slots(c.pages[u].Doc, c.Time)
		c.countRows(g, u, p, slots[u])

		if len(p.Keys) == 0 && !p.New && !(g.Unread && gs.LastRead == "") {
			p.Keys = keysOf(ls)
			continue
		}
		if ch := compare(u, ls, saved, understood(c.pages[u].Doc, slots[u], gs.Shows, c.Now)); ch.News {
			changes = append(changes, ch)
		} else {
			p.Keys = keysOf(ls)
		}
	}
	c.updateSoldOut(g, gs, slots)
	c.findGone(g, gs)
	return changes
}

// replaced reports whether a season's page was taken down after we found another season's.
func replaced(u string, gs *GroupState, pages map[string]fetched, thisYear int) bool {
	if !pages[u].Missing {
		return false
	}
	if year, _ := lastYear(lastPart(u)); year > thisYear || year == 0 && gs.Found[u] == "" {
		return false
	}
	for f := range gs.Found {
		if f != u && pages[f].Doc != nil {
			return true
		}
	}
	return false
}

// load returns a page's lines, or nil when it can't be used this time. It's quiet about pages we expect to fail.
func (c *checker) load(u string, p *PageState, listing, quiet bool) []line {
	f := c.pages[u]
	fail := func(why string) []line {
		if p.Bad == "" {
			p.Bad = c.Today
		}
		p.Why = why
		if !quiet && p.Read != "" && p.Bad <= c.daysAgo(badDays) {
			c.problems["page "+u] = fmt.Sprintf("Can't read %s since %s: %s", u, p.Bad, why)
		}
		return nil
	}
	if f.Doc == nil {
		return fail(f.Err)
	}
	ls := pageLines(f.Doc, listing, c.Time)
	if len(ls) < minLines {
		return fail("the page is nearly empty")
	}
	// A short page is often an error page, so believe it the second time.
	if n := len(keysOf(ls)); n*10 < len(p.Keys)*6 {
		p.Short++
		if p.Short < 2 {
			return fail(fmt.Sprintf("the page is much shorter than usual (%d lines, was %d)", n, len(p.Keys)))
		}
	} else {
		p.Short = 0
	}
	p.Bad, p.Why, p.Read = "", "", c.Today
	return ls
}

// countRows notices when the ticket reader stops finding a page's performances.
func (c *checker) countRows(g *shows.Group, u string, p *PageState, slots []reader.Slot) {
	var now []string
	for _, s := range slots {
		if s.When > c.Now {
			now = append(now, s.When)
		}
	}
	slices.Sort(now)
	now = slices.Compact(now)
	feed := c.feedTimes(g)
	expected, found := 0, 0
	for _, w := range p.Rows {
		// The reader can put a date on a time that has none, so believe the group's feed over an old row.
		if len(feed) > 0 && w <= feed[len(feed)-1] && !slices.Contains(feed, w) {
			continue
		}
		if w > c.Now {
			expected++
			if slices.Contains(now, w) {
				found++
			}
		}
	}
	if expected < 3 || found*2 >= expected || p.RowsLost >= 5 {
		p.Rows, p.RowsLost = now, 0
		return
	}
	if p.RowsLost++; p.RowsLost >= 2 {
		c.problems["rows "+u] = fmt.Sprintf("%s: the ticket reader finds %d of the %d performances it used to on %s", g.Name, found, expected, u)
	}
}

// feedTimes lists the performances in a group's event feed, or nothing if it has none.
func (c *checker) feedTimes(g *shows.Group) []string {
	var out []string
	for _, u := range g.Pages {
		if d := c.pages[u].Doc; d != nil && d.Feed {
			for _, e := range d.Events {
				if when, ok := reader.EventTime(e.Start); ok {
					out = append(out, when)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func (c *checker) updateSoldOut(g *shows.Group, gs *GroupState, slots map[string][]reader.Slot) {
	uses := map[string]int{}
	for _, u := range g.Pages {
		uses[u] += 2
	}
	for _, s := range gs.Shows {
		if !s.Over(c.Today) {
			for _, u := range s.SourceURLs {
				uses[u]++
			}
		}
	}
	for _, s := range gs.Shows {
		if s.Over(c.Today) {
			continue
		}
		if n := len(s.SoldOutPerformances); s.SoldOut == shows.Some && n > 0 && s.SoldOutPerformances[n-1] < c.Now {
			s.SoldOut, s.SoldOutEvidence, s.SoldOutPerformances = shows.Unknown, "", nil
		}
		var own, shared [][]reader.Slot
		stale := len(s.SourceURLs) > 0
		for _, u := range s.SourceURLs {
			if p := gs.Pages[u]; p != nil && (p.Bad == "" || p.Bad > c.daysAgo(unknownAfter)) {
				stale = false
			}
			if uses[u] == 1 {
				own = append(own, slots[u])
			} else {
				shared = append(shared, slots[u])
			}
		}
		was := s.SoldOut
		if stale {
			s.SoldOut, s.SoldOutEvidence, s.SoldOutPerformances = shows.Unknown, "", nil
		} else {
			reader.UpdateSoldOut(s, own, shared, c.Now)
		}
		if s.SoldOut != was {
			c.log("%s: sold out %s, was %s: %s", s.ID, s.SoldOut, was, s.SoldOutEvidence)
		}
	}
}

// findGone hides shows whose titles have left the group's pages.
func (c *checker) findGone(g *shows.Group, gs *GroupState) {
	if c.siteDown(g, gs) {
		return
	}
	text := map[string]string{}
	for u := range gs.Pages {
		if d := c.pages[u].Doc; d != nil && gs.Pages[u].Bad == "" {
			text[u] = titleText(d)
		}
	}
	var gone []*shows.Show
	watched := 0
	for _, s := range gs.Shows {
		if s.Over(c.Today) || s.Cancelled || len(s.SourceURLs) == 0 {
			continue
		}
		seen, unsure := false, false
		for _, u := range append(slices.Clone(g.Pages), s.SourceURLs...) {
			if t, ok := text[u]; ok {
				seen = seen || strings.Contains(t, "-"+shows.Slug(s.Title)+"-")
			} else if !c.pages[u].Missing && !(gs.Found[u] != "" && gs.Pages[u].Read == "") {
				unsure = true
			}
		}
		switch {
		case seen:
			s.TitleSeen, s.Gone = true, 0
		case !unsure && s.TitleSeen:
			gone = append(gone, s)
		}
		if s.TitleSeen && !hidden(s) {
			watched++
		}
	}
	fresh := 0
	for _, s := range gone {
		if !hidden(s) {
			fresh++
		}
	}
	if fresh >= 3 && fresh*2 > watched {
		c.problems["gone "+g.ID] = fmt.Sprintf("%s: %d of its %d shows left its pages at once, so I kept them. %s", g.Name, fresh, watched, strings.Join(g.Pages, " "))
		return
	}
	for _, s := range gone {
		if s.Gone++; s.Gone == goneRuns {
			c.log("%s: no longer on its pages", s.ID)
		}
	}
}

// siteDown reports whether all the pages that list a group's shows failed in the last few days. That's
// more likely an outage than the end of every show, even when the site says the pages don't exist.
func (c *checker) siteDown(g *shows.Group, gs *GroupState) bool {
	since := ""
	for _, u := range g.Pages {
		p := gs.Pages[u]
		if p == nil || p.Bad == "" {
			return false
		}
		since = max(since, p.Bad)
	}
	return since > c.daysAgo(badDays)
}

func titleText(d *page.Doc) string {
	var b strings.Builder
	b.WriteString(d.Title)
	for _, l := range d.Lines {
		b.WriteByte(' ')
		b.WriteString(l)
	}
	for _, e := range d.Events {
		b.WriteByte(' ')
		b.WriteString(e.Name)
	}
	for _, l := range slices.Concat(d.Links, d.Images) {
		b.WriteByte(' ')
		b.WriteString(l.Text)
	}
	return "-" + shows.Slug(b.String()) + "-"
}

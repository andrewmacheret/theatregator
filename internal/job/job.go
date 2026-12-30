// Package job is the daily run: read every page, update the shows, publish them, and say what broke.
package job

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andrewmacheret/theatregator/internal/dates"
	"github.com/andrewmacheret/theatregator/internal/fetch"
	"github.com/andrewmacheret/theatregator/internal/gemini"
	"github.com/andrewmacheret/theatregator/internal/page"
	"github.com/andrewmacheret/theatregator/internal/posters"
	"github.com/andrewmacheret/theatregator/internal/shows"
	"github.com/andrewmacheret/theatregator/internal/store"
)

const (
	hosts      = 24 // sites read at once
	aiTries    = 3  // times the AI can fail on a change before we give up on it
	aiWait     = 5  // days a change can wait for the AI before we say so
	extraPages = 6  // newly linked pages to show the AI
	newFirst   = 2  // groups nobody has read yet that the AI reads before the changes
	posterDays = 7  // days before trying a broken picture again
)

type Job struct {
	Fetch     func(string) (*fetch.Page, error)
	State     store.Store
	Public    store.Store
	AI        *gemini.Client // nil for no AI
	NoPosters bool
	Now       func() time.Time
	Mail      func(subject, body string) error
	Log       func(string, ...any)
	// StopAI is how long into the run to stop asking the AI, so there's time to publish.
	StopAI time.Duration
	Seed   *shows.Seed // for tests
}

// List is the file the website reads.
type List struct {
	Updated string        `json:"updated"`
	Types   []shows.Type  `json:"types"`
	Groups  []PublicGroup `json:"groups"`
	Venues  []PublicVenue `json:"venues"`
	Towns   []shows.Town  `json:"towns"`
	Shows   []*shows.Show `json:"shows"`

	unmapped []string // venues that aren't on the map
}

type PublicGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	City string `json:"city,omitempty"`
	Kind string `json:"kind"`
}

type PublicVenue struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	City string  `json:"city"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Home string  `json:"home,omitempty"` // the group it belongs to
}

func (j *Job) Run() error {
	began := j.Now()
	c := newClock(began.In(dates.Seattle))
	seed := j.Seed
	if seed == nil {
		var err error
		if seed, err = shows.LoadSeed(); err != nil {
			return err
		}
	}
	places, err := shows.LoadMap()
	if err != nil {
		return err
	}
	st, err := loadState(j.State, seed)
	if err != nil {
		return err
	}
	problems := map[string]string{}

	var want, homes []string
	for i := range seed.Groups {
		g := &seed.Groups[i]
		gs := st.Groups[g.ID]
		useFound(g, gs, c)
		skipOffLimits(g, gs)
		want = append(want, groupURLs(g, gs, c.Today)...)
		if u := homePage(g); u != "" {
			homes = append(homes, u)
		}
	}
	pages := j.fetchAll(want, c.Time)
	// Home pages come after the pages we need, since a site that refuses one page isn't asked for more.
	homes = slices.DeleteFunc(homes, func(u string) bool { _, ok := pages[u]; return ok })
	maps.Copy(pages, j.fetchAll(homes, c.Time))
	var found []string
	for i := range seed.Groups {
		g := &seed.Groups[i]
		for _, u := range findPages(g, st.Groups[g.ID], pages, c) {
			j.Log("found: %s for %s", u, g.Name)
			found = append(found, u)
		}
	}
	maps.Copy(pages, j.fetchAll(found, c.Time))
	ok := 0
	for u, f := range pages {
		if f.Doc != nil {
			ok++
		} else {
			j.Log("can't read %s: %s", u, f.Err)
		}
	}
	j.Log("read %d of %d pages in %s", ok, len(pages), j.Now().Sub(began).Round(time.Second))
	if ok*2 < len(pages) {
		return fmt.Errorf("only %d of %d pages could be read", ok, len(pages))
	}

	check := &checker{clock: c, pages: pages, problems: problems, log: j.Log}
	waiting := map[string][]change{}
	var queue []*shows.Group
	for i := range seed.Groups {
		g := &seed.Groups[i]
		gs := st.Groups[g.ID]
		changes := check.check(g, gs)
		if len(changes) == 0 {
			gs.Since, gs.Failures = "", 0
			continue
		}
		if gs.Since == "" {
			gs.Since = c.Today
		}
		waiting[g.ID] = changes
		queue = append(queue, g)
		for _, ch := range changes {
			j.Log("changed: %s %s", ch.URL, newsIn(ch))
		}
	}
	queue = inTurn(queue, st)
	for i, g := range queue {
		gs := st.Groups[g.ID]
		if j.AI == nil || j.StopAI > 0 && j.Now().Sub(began) > j.StopAI {
			break
		}
		left, err := j.AI.Left()
		if err != nil {
			return err
		}
		if left == 0 {
			j.Log("no AI calls left, %d groups wait", len(queue)-i)
			break
		}
		err = j.read(g, gs, waiting[g.ID], pages, c, problems, st.AIReads)
		var refused *gemini.RejectedError
		if errors.As(err, &refused) {
			problems["gemini"] = err.Error()
			break
		}
	}
	for _, g := range queue {
		if gs := st.Groups[g.ID]; gs.Since != "" && gs.Since <= c.daysAgo(aiWait) && !g.Unread {
			problems["waiting "+g.ID] = fmt.Sprintf("%s has changes that have waited for the AI since %s", g.Name, gs.Since)
		}
	}

	list := publicList(seed, places, st, c)
	if !j.NoPosters {
		j.posters(list, st, c)
	}
	for _, s := range list.Shows {
		if p := st.Posters[s.Image]; p != nil {
			s.Poster = p.Name
		}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := j.Public.Put("shows.json", b, "application/json", "max-age=300"); err != nil {
		return err
	}
	j.Log("published %d shows, %d KB", len(list.Shows), len(b)>>10)

	mailErr := errors.Join(j.report(st, problems, c.Today), j.summarize(seed, st, list, problems, c))
	st.Updated = c.Now
	return errors.Join(mailErr, saveState(j.State, st))
}

// inTurn puts the groups that have waited longest first. A few that nobody has read yet go before them,
// or they'd never get a turn, and the rest of those go last.
func inTurn(queue []*shows.Group, st *State) []*shows.Group {
	var unread, changed []*shows.Group
	for _, g := range queue {
		if g.Unread && st.Groups[g.ID].LastRead == "" {
			unread = append(unread, g)
		} else {
			changed = append(changed, g)
		}
	}
	for _, list := range [][]*shows.Group{unread, changed} {
		slices.SortStableFunc(list, func(a, b *shows.Group) int {
			return strings.Compare(st.Groups[a.ID].Since, st.Groups[b.ID].Since)
		})
	}
	n := min(newFirst, len(unread))
	return slices.Concat(unread[:n], changed, unread[n:])
}

func newsIn(c change) string {
	var out []string
	for i, l := range c.Lines {
		if c.New[i] && l.News {
			out = append(out, l.Text)
		}
	}
	n := len(out)
	return fmt.Sprintf("(%d lines) %.300s", n, strings.Join(out[:min(n, 4)], " / "))
}

var placeholder = regexp.MustCompile(`\{(today|month|year)(?:\+(\d+))?\}`)

// address fills in a page's placeholders: {today}, and {month+2} and {year+2} for two months from now.
func address(u string, now time.Time) string {
	return placeholder.ReplaceAllStringFunc(u, func(s string) string {
		m := placeholder.FindStringSubmatch(s)
		n, _ := strconv.Atoi(m[2])
		t := time.Date(now.Year(), now.Month()+time.Month(n), 1, 0, 0, 0, 0, now.Location())
		switch m[1] {
		case "month":
			return strconv.Itoa(int(t.Month()))
		case "year":
			return strconv.Itoa(t.Year())
		}
		return now.Format(time.DateOnly)
	})
}

// skipOffLimits stops reading pages that were saved before their site became off limits.
func skipOffLimits(g *shows.Group, gs *GroupState) {
	off := func(u string) bool {
		p, err := url.Parse(u)
		return err == nil && fetch.OffLimits(p.Hostname())
	}
	g.Pages = slices.DeleteFunc(g.Pages, off)
	for _, s := range gs.Shows {
		s.SourceURLs = slices.DeleteFunc(s.SourceURLs, off)
	}
}

// fetchAll reads pages from many sites at once, and one at a time from each.
func (j *Job) fetchAll(urls []string, now time.Time) map[string]fetched {
	byHost := map[string][]string{}
	slices.Sort(urls)
	for _, u := range slices.Compact(urls) {
		p, err := url.Parse(address(u, now))
		if err != nil {
			continue
		}
		byHost[p.Host] = append(byHost[p.Host], u)
	}
	out := map[string]fetched{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	busy := make(chan bool, hosts)
	// The sites with the most pages take longest, so they start first.
	for _, h := range slices.SortedFunc(maps.Keys(byHost), func(a, b string) int { return len(byHost[b]) - len(byHost[a]) }) {
		busy <- true
		wg.Go(func() {
			defer func() { <-busy }()
			for _, u := range byHost[h] {
				f := j.fetch(address(u, now))
				mu.Lock()
				out[u] = f
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out
}

func (j *Job) fetch(u string) fetched {
	p, err := j.Fetch(u)
	if err != nil {
		return fetched{Err: err.Error()}
	}
	switch {
	case p.Challenge:
		return fetched{Err: "the site asks for proof that we're human"}
	case p.Status == 404 || p.Status == 410:
		return fetched{Err: "the page is gone", Missing: true}
	case p.Status != 200:
		return fetched{Err: fmt.Sprintf("status %d", p.Status)}
	}
	d, err := page.Parse(p.Final, p.Type, p.Body)
	if err != nil {
		return fetched{Err: err.Error()}
	}
	return fetched{Doc: d}
}

// read asks the AI about a group's changes.
func (j *Job) read(g *shows.Group, gs *GroupState, changes []change, pages map[string]fetched, c clock, problems map[string]string, reads map[string]int) error {
	asked := slices.Clone(changes)
	var docs []*page.Doc
	var links []string
	for _, ch := range changes {
		docs = append(docs, pages[ch.URL].Doc)
		for i, l := range ch.Lines {
			if u, ok := strings.CutPrefix(l.Text, "Link: "); ok && ch.New[i] && pages[u].Doc == nil {
				links = append(links, u)
			}
		}
	}
	if len(links) > extraPages && gs.LastRead == "" && g.Unread {
		links = nil // everything is new, so these say nothing about what matters
	}
	for _, u := range links[:min(len(links), extraPages)] {
		if f := j.fetch(u); f.Doc != nil {
			asked = append(asked, compare(u, pageLines(f.Doc, false, c.Time), nil, nil))
			docs = append(docs, f.Doc)
		}
	}
	q := newQuestion(g, gs.Shows, asked, docs, c)
	r, err := j.AI.Ask(system, q.text, schema)
	if err != nil {
		var refused *gemini.RejectedError
		if errors.Is(err, gemini.ErrSpent) || errors.As(err, &refused) {
			return err
		}
	}
	var did, rejected []string
	if err == nil {
		if did, rejected, err = q.apply(r.Text, r.Model, gs, c); err == nil {
			reads[r.Model]++
		}
	}
	if err == nil && len(did) == 0 && len(rejected) > 0 {
		err = errors.New(strings.Join(rejected, "; "))
	}
	if err != nil {
		gs.Failures++
		j.Log("%s: the AI failed, try %d: %v", g.ID, gs.Failures, err)
		if gs.Failures < aiTries {
			return err
		}
		problems["ai "+g.ID] = fmt.Sprintf("%s: the AI couldn't read its changes in %d tries, so they were skipped. %v. Pages: %s", g.Name, aiTries, err, addresses(changes, c.Time))
	} else if len(rejected) > 0 {
		problems["ai "+g.ID] = fmt.Sprintf("%s: the AI's answer didn't match the pages, so I left out part of it. %s. Pages: %s", g.Name, strings.Join(rejected, "; "), addresses(changes, c.Time))
	}
	j.Log("%s: AI read %d pages: %s", g.ID, len(asked), strings.Join(did, ", "))
	for _, ch := range changes {
		gs.Pages[ch.URL].Keys = keysOf(ch.Lines)
	}
	gs.Since, gs.Failures, gs.LastRead = "", 0, c.Today
	return nil
}

func addresses(changes []change, now time.Time) string {
	var out []string
	for _, ch := range changes {
		out = append(out, address(ch.URL, now))
	}
	return strings.Join(out, " ")
}

// publicList merges every group's shows into the file for the website.
func publicList(seed *shows.Seed, places *shows.Map, st *State, c clock) *List {
	byGroup := map[string][]*shows.Show{}
	for _, g := range seed.Groups {
		for _, s := range st.Groups[g.ID].Shows {
			if !hidden(s) && !s.Over(c.Today) {
				byGroup[g.ID] = append(byGroup[g.ID], s)
			}
		}
	}
	list := &List{Updated: c.Time.Format(time.RFC3339), Shows: shows.Merge(seed.Groups, byGroup, seed.Same)}
	shows.Sort(list.Shows, c.Today)
	list.Types = slices.Concat(shows.Kinds, shows.Who)
	has := map[string]bool{}
	for _, s := range list.Shows {
		for _, name := range places.Locate(s, seed.Groups) {
			if line := name + " (" + s.Title + ")"; !slices.Contains(list.unmapped, line) {
				list.unmapped = append(list.unmapped, line)
			}
		}
		for _, id := range slices.Concat(s.Venues, s.Towns) {
			has["at "+id] = true
		}
		for _, id := range s.Groups {
			has[id] = true
		}
		for i, src := range s.Sources {
			urls := slices.Clone(src.URLs)
			for k, u := range urls {
				read := ""
				if p := st.Groups[src.Group].Pages[u]; p != nil {
					read = p.Read
				}
				if i == 0 && k == 0 || read < s.Checked {
					s.Checked = read
				}
				urls[k] = address(u, c.Time)
			}
			s.Sources[i].URLs = urls
		}
	}
	for _, g := range seed.Groups {
		if has[g.ID] {
			list.Groups = append(list.Groups, PublicGroup{g.ID, g.Name, g.URL, g.City, g.Kind})
		}
	}
	for _, v := range places.Venues {
		if has["at "+v.ID] {
			list.Venues = append(list.Venues, PublicVenue{v.ID, v.Name, v.City, v.Lat, v.Lon, v.Home})
		}
	}
	for _, t := range places.Towns {
		if has["at "+t.Name] {
			list.Towns = append(list.Towns, t)
		}
	}
	return list
}

// posters saves small copies of pictures we haven't copied yet.
func (j *Job) posters(list *List, st *State, c clock) {
	want := map[string]bool{}
	byHost := map[string][]string{}
	for _, s := range list.Shows {
		if s.Image == "" || want[s.Image] {
			continue
		}
		want[s.Image] = true
		if p := st.Posters[s.Image]; p != nil && (p.Name != "" || p.Bad > c.daysAgo(posterDays)) {
			continue
		}
		if u, err := url.Parse(s.Image); err == nil {
			byHost[u.Host] = append(byHost[u.Host], s.Image)
		}
	}
	maps.DeleteFunc(st.Posters, func(u string, _ *Poster) bool { return !want[u] })
	var mu sync.Mutex
	var wg sync.WaitGroup
	busy := make(chan bool, hosts)
	resizing := make(chan bool, 2) // a large picture takes a lot of memory
	for _, urls := range byHost {
		wg.Go(func() {
			busy <- true
			defer func() { <-busy }()
			for _, u := range urls {
				p := &Poster{Name: posters.Name(u)}
				if err := j.poster(u, p.Name, resizing); err != nil {
					j.Log("no poster from %s: %v", u, err)
					p = &Poster{Bad: c.Today}
				}
				mu.Lock()
				st.Posters[u] = p
				mu.Unlock()
			}
		})
	}
	wg.Wait()
}

func (j *Job) poster(u, name string, resizing chan bool) error {
	p, err := j.Fetch(strings.ReplaceAll(u, " ", "%20"))
	if err != nil {
		return err
	}
	if p.Status != 200 {
		return fmt.Errorf("status %d", p.Status)
	}
	resizing <- true
	thumb, large, err := posters.Resize(p.Body)
	<-resizing
	if err != nil {
		return err
	}
	const year = "max-age=31536000, immutable"
	return errors.Join(
		j.Public.Put("posters/"+name+"-s.jpg", thumb, "image/jpeg", year),
		j.Public.Put("posters/"+name+"-l.jpg", large, "image/jpeg", year),
	)
}

// report emails the problems that are new since the last run.
func (j *Job) report(st *State, problems map[string]string, today string) error {
	var fresh []string
	now := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(problems)) {
		j.Log("problem: %s", problems[k])
		since, old := st.Problems[k]
		if !old {
			fresh = append(fresh, problems[k])
			since = today
		}
		now[k] = since
	}
	if len(fresh) > 0 {
		subject := fmt.Sprintf("Theatregator: %d new problems", len(fresh))
		if len(fresh) == 1 {
			subject = "Theatregator: 1 new problem"
		}
		body := strings.Join(fresh, "\n\n")
		if n := len(now) - len(fresh); n > 0 {
			body += fmt.Sprintf("\n\nStill broken from before: %d. The rest is in the log.", n)
		}
		if err := j.Mail(subject, body+"\n"); err != nil {
			return err // not marked as sent, so the next run tries again
		}
	}
	st.Problems = now
	return nil
}

package job

import (
	"hash/fnv"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andrewmacheret/seattle-shows/internal/dates"
	"github.com/andrewmacheret/seattle-shows/internal/page"
	"github.com/andrewmacheret/seattle-shows/internal/reader"
	"github.com/andrewmacheret/seattle-shows/internal/shows"
)

// line is a line of a page, or an event or link on it.
type line struct {
	Text string // what the AI sees
	Key  string // what we compare; "" for lines that change without meaning anything
	News bool   // worth reading if it's new
}

var (
	noise    = regexp.MustCompile(`(?i)^[\d\s/.,:|-]*$|\bonly \d+ available\b|©|\bcopyright\b|\ball rights reserved\b`)
	newsWord = regexp.MustCompile(`(?i)\bsold[\s-]?out\b|\bcancel|\bpostpone|\bextended\b|\bextension\b|\badded\b|\bnew dates?\b`)
	price    = regexp.MustCompile(`\$\s?\d`)
	// Pages that never list a show
	dullPath = regexp.MustCompile(`(?i)/(?:blog|news|press|donat\w*|support|give|giving|audition\w*|cart|checkout|login|log-in|account|jobs?|careers?|employment|staff|board|about\w*|contact\w*|privacy\w*|terms\w*|faqs?|class(?:es)?|camps?|volunteer\w*|sponsor\w*|rent\w*|tag|category|author|feed|wp-\w+)(?:/|$|\?)|\.(?:pdf|jpe?g|png|webp|zip|ics)$|/cdn-cgi/`)
)

func key(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}

// hasNews reports whether a line gives a date to come, a time, a price or a change to a show.
func hasNews(s string, today time.Time) bool {
	if newsWord.MatchString(s) || price.MatchString(s) {
		return true
	}
	ms := dates.Find(s)
	for _, m := range ms {
		if t, ok := m.Resolve(today); ok && !t.Before(today) {
			return true
		}
	}
	return len(ms) == 0 && len(s) < 300 && len(dates.Clocks(s)) > 0
}

// pageLines returns everything on a page that we compare. Links count on the pages where a group lists its shows.
func pageLines(d *page.Doc, listing bool, today time.Time) []line {
	out := make([]line, 0, len(d.Lines)+len(d.Events))
	for _, l := range d.Lines {
		x := line{Text: l}
		if !noise.MatchString(l) {
			x.Key, x.News = l, hasNews(l, today)
		}
		out = append(out, x)
	}
	for _, e := range d.Events {
		text := "Event: " + strings.Join([]string{e.Name, e.Start, e.Venue, e.URL}, " | ")
		x := line{Text: text, Key: text}
		if t, ok := reader.EventTime(e.Start); ok {
			x.News = t >= today.Format(time.DateOnly)
		} else {
			x.News = e.Start >= today.Format(time.DateOnly)
		}
		if len(e.Prices) > 0 {
			x.Text += " | prices " + strings.Join(e.Prices, ", ")
		}
		out = append(out, x)
	}
	if listing {
		for _, u := range siteLinks(d) {
			out = append(out, line{Text: "Link: " + u, Key: "Link: " + u, News: true})
		}
	}
	return out
}

func bareHost(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Host), "www.") }

// siteLinks returns a page's links to other pages of the same site that could be about a show.
func siteLinks(d *page.Doc) (out []string) {
	base, err := url.Parse(d.URL)
	if err != nil {
		return nil
	}
	for _, l := range d.Links {
		s, _, _ := strings.Cut(l.URL, "#")
		u, err := url.Parse(s)
		if err == nil && bareHost(u) == bareHost(base) && strings.Trim(u.Path, "/") != "" && !dullPath.MatchString(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// change is what's new on a page.
type change struct {
	URL   string
	Lines []line
	New   map[int]bool // indexes in Lines
	News  bool
}

// compare finds the lines of a page that aren't in any of the group's saved pages. known holds the
// lines the ticket reader understood.
func compare(u string, ls []line, saved map[uint32]bool, known map[int]bool) change {
	c := change{URL: u, Lines: ls, New: map[int]bool{}}
	for i, l := range ls {
		if l.Key != "" && !saved[key(l.Key)] && !known[i] {
			c.New[i] = true
			c.News = c.News || l.News
		}
	}
	return c
}

// understood returns the lines of a page that are about performances we already have. A regular show's
// new dates in event data are added to it here, so they don't need the AI.
func understood(d *page.Doc, slots []reader.Slot, list []*shows.Show, now string) map[int]bool {
	out := map[int]bool{}
	for i, e := range d.Events {
		when, ok := reader.EventTime(e.Start)
		if !ok {
			continue
		}
		for _, s := range list {
			if shows.Slug(e.Name) != shows.Slug(s.Title) || s.End != "" && when[:10] > s.End {
				continue
			}
			if s.Recurring != "" && when >= now && !slices.Contains(s.Performances, when) {
				s.Performances = append(s.Performances, when)
				slices.Sort(s.Performances)
			}
			if slices.Contains(s.Performances, when) || when < now {
				out[len(d.Lines)+i] = true // pageLines puts events after the lines
			}
		}
	}
	for _, s := range slots {
		if slices.ContainsFunc(list, func(x *shows.Show) bool { return slices.Contains(x.Performances, s.When) }) {
			for _, i := range s.Lines {
				out[i] = true
			}
		}
	}
	return out
}

func keysOf(ls []line) []uint32 {
	out := make([]uint32, 0, len(ls))
	for _, l := range ls {
		if l.Key != "" {
			out = append(out, key(l.Key))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

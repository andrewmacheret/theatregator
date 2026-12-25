package job

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andrewmacheret/theatregator/internal/page"
	"github.com/andrewmacheret/theatregator/internal/reader"
	"github.com/andrewmacheret/theatregator/internal/shows"
)

const sameRun = 30 // days between two performances before they're separate visits by the same act

var (
	notAShow = regexp.MustCompile(`(?i)^closed\b|\bprivate (?:event|party)\b|\bopen mic\b|\bmonday mic\b|\bnew talent\b|\bwatch party\b|\bgraduation\b|\bclass(?:es)?\b|\bworkshop\b|\bbingo\b|\btrivia\b|\bpsychic\b|\bmedium\b|\bpodcast\b`)
	offer    = regexp.MustCompile(`(?i)\s*[-–—(]*\s*\$\d+ tickets?!*\)?\s*$`)
	rules    = regexp.MustCompile(`(?is)\b(?:(?:this|all) shows? (?:is|are)\b|shows starting at\b|seats only guaranteed|ticket price is|vip tickets\b|(?:ticket information|tickets) pre-?sale).*`) // what clubs say about tickets, not the act
	drag     = regexp.MustCompile(`(?i)\bdrag\b`)
)

// readEvents replaces a group's shows with the events on its pages. It's for groups like comedy
// clubs, whose pages list every show in event data, so there's nothing for the AI to work out.
func (c *checker) readEvents(g *shows.Group, gs *GroupState) {
	type act struct {
		title string
		times []string
		first page.Event
	}
	acts := map[string]*act{}
	links := map[string]string{}
	for _, u := range g.Pages {
		p := gs.Pages[u]
		if p == nil {
			p = &PageState{}
			gs.Pages[u] = p
		}
		if c.load(u, p, false, false) == nil {
			return // keep what we have
		}
		for _, l := range c.pages[u].Doc.Links {
			if k := shows.Slug(l.Text); k != "" && links[k] == "" {
				links[k] = l.URL
			}
		}
		for _, e := range c.pages[u].Doc.Events {
			when, ok := reader.EventTime(e.Start)
			title := strings.TrimSpace(offer.ReplaceAllString(e.Name, ""))
			if !ok || when < c.Now || title == "" || notAShow.MatchString(title) {
				continue
			}
			k := shows.Slug(title)
			if acts[k] == nil {
				acts[k] = &act{title: title, first: e}
			}
			acts[k].times = append(acts[k].times, when)
		}
	}
	if len(acts) == 0 {
		c.problems["events "+g.ID] = fmt.Sprintf("%s: there's no event data on %s anymore, so I kept its shows", g.Name, strings.Join(g.Pages, " "))
		return
	}
	var out []*shows.Show
	for _, k := range slices.Sorted(maps.Keys(acts)) {
		a := acts[k]
		slices.Sort(a.times)
		for _, run := range runs(slices.Compact(a.times)) {
			s := &shows.Show{
				Title: a.title, Start: run[0][:10], End: run[len(run)-1][:10], Performances: run, PerformancesComplete: true,
				Venue: g.Name, City: g.City, Image: a.first.Image, Description: cut(rules.ReplaceAllString(a.first.About, ""), 200),
				SoldOut: shows.Unknown, PerformedBy: "professional", SourceURLs: slices.Clone(g.Pages),
			}
			s.ShowURL = links[k]
			if s.ShowURL == "" {
				s.ShowURL = a.first.URL
			}
			if s.Types = []string{g.Events}; drag.MatchString(a.title) {
				s.Types = []string{"cabaret"}
			}
			for _, old := range gs.Shows {
				if shows.Slug(old.Title) == k && old.Start <= s.End && s.Start <= old.End {
					s.ID = old.ID
					s.Start = min(s.Start, old.Start) // the pages drop performances that are over
				}
			}
			if s.ID == "" {
				s.ID = shows.NewID(g.ID, s, slices.Concat(gs.Shows, out))
			}
			out = append(out, s)
		}
	}
	gs.Shows, gs.LastRead = out, c.Today
}

// runs splits performance times where there's a long gap.
func runs(times []string) (out [][]string) {
	var last time.Time
	for _, t := range times {
		day, _ := time.Parse(time.DateOnly, t[:10])
		if len(out) == 0 || day.Sub(last) > sameRun*24*time.Hour {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], t)
		last = day
	}
	return out
}

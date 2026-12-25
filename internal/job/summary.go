package job

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andrewmacheret/theatregator/internal/shows"
)

const (
	summaryMonths = 1  // months between summaries
	quietDays     = 45 // days a group can have no shows before a summary says so
	mostNames     = 30 // possible new groups in one summary
)

// summaryDue reports whether it's the first run in a month that gets a summary.
func summaryDue(last string, now time.Time) bool {
	t, err := time.Parse(time.DateOnly, last)
	return err != nil || (now.Year()-t.Year())*12+int(now.Month())-int(t.Month()) >= summaryMonths
}

// summarize emails what a person should look at now and then.
func (j *Job) summarize(seed *shows.Seed, st *State, list *List, problems map[string]string, c clock) error {
	for _, g := range list.Groups {
		gs := st.Groups[g.ID]
		gs.LastShow, gs.Quiet = c.Today, ""
	}
	if !summaryDue(st.Summary, c.Time) {
		return nil
	}

	var b strings.Builder
	section := func(title, about string, lines []string) {
		if len(lines) > 0 {
			fmt.Fprintf(&b, "\n\n%s (%d)\n%s\n\n- %s", strings.ToUpper(title), len(lines), about, strings.Join(lines, "\n- "))
		}
	}
	var reads []string
	total := 0
	for _, m := range slices.Sorted(maps.Keys(st.AIReads)) {
		reads = append(reads, fmt.Sprintf("%s %d", m, st.AIReads[m]))
		total += st.AIReads[m]
	}
	fmt.Fprintf(&b, "%d shows from %d groups and venues are listed today.", len(list.Shows), len(list.Groups))
	if total > 0 {
		fmt.Fprintf(&b, "\nAI reads since the last summary, by model: %s.", strings.Join(reads, ", "))
	} else {
		b.WriteString("\nThe AI hasn't read anything since the last summary.")
	}

	var broken, quiet, found, still []string
	for _, k := range slices.Sorted(maps.Keys(problems)) {
		broken = append(broken, fmt.Sprintf("%s (told you %s)", problems[k], cmp.Or(st.Problems[k], c.Today)))
	}
	var marked []*GroupState
	for i := range seed.Groups {
		g := &seed.Groups[i]
		gs := st.Groups[g.ID]
		for _, u := range slices.Sorted(maps.Keys(gs.Found)) {
			if p := gs.Pages[u]; gs.Found[u] > st.Summary && p != nil && p.Bad == "" {
				found = append(found, g.Name+": "+u)
			}
		}
		ended := gs.LastShow != "" && gs.LastShow <= c.daysAgo(quietDays)
		neverHad := gs.LastShow == "" && g.Unread && gs.LastRead != ""
		switch {
		case !ended && !neverHad:
		case gs.Quiet != "":
			still = append(still, g.Name)
		default:
			why := "no shows since " + gs.LastShow
			if neverHad {
				why = "added, but no shows found on its pages"
			}
			quiet = append(quiet, fmt.Sprintf("%s: %s\n  %s", g.Name, why, g.URL))
			marked = append(marked, gs)
		}
	}
	names, lines := newNames(seed, list, st.Named)

	section("Still broken", "These were emailed when they started.", broken)
	section("Gone quiet", fmt.Sprintf("No shows for %d days. The group may have closed, moved its site or be between seasons.", quietDays), quiet)
	section("Possible new groups", "Named in other listings, but not tracked. Many are touring acts or solo performers. Each is only mentioned once.", lines)
	section("Places not on the map", "The distance filter uses the middle of town for these. Add them to internal/shows/venues.json.", list.unmapped)
	section("Now also reading", "Pages the job found by itself. Nothing to do unless one looks wrong.", found)
	if len(still) > 0 {
		fmt.Fprintf(&b, "\n\nStill quiet from earlier summaries: %s.", strings.Join(still, ", "))
	}
	if len(broken)+len(quiet)+len(lines)+len(list.unmapped) == 0 {
		b.WriteString("\n\nNothing needs you.")
	} else {
		b.WriteString("\n\nTo act on any of this, paste this email into a Copilot session for andrewmacheret/seattle-shows and say what to fix or add.")
	}
	if err := j.Mail("Theatregator: "+c.Time.Format("January 2006")+" summary", b.String()+"\n"); err != nil {
		return err // not marked as sent, so the next run tries again
	}
	st.Summary, st.AIReads = c.Today, map[string]int{}
	for _, gs := range marked {
		gs.Quiet = c.Today
	}
	for _, n := range names {
		st.Named[n] = c.Today
	}
	return nil
}

var (
	together = regexp.MustCompile(`(?i)\s*(?:,|/|\+|&|;|\bin association with\b|\bpresented by\b|\bpresents\b|\bwith\b|\band\b)\s*`)
	filler   = regexp.MustCompile(`\b(?:the|theatre|theater|company|productions?|co|inc|llc)\b|-`)
)

// core is a group's name without the words that vary from one listing to the next.
func core(name string) string { return filler.ReplaceAllString(shows.Slug(name), "") }

// newNames finds producers in the list that aren't groups we know, and haven't been in a summary.
// It returns what to remember each by, and its line in the email.
func newNames(seed *shows.Seed, list *List, named map[string]string) (keys, lines []string) {
	var known []string
	for _, g := range seed.Groups {
		if n := core(g.Name); n != "" {
			known = append(known, n)
		}
	}
	isKnown := func(name string) bool {
		n := core(name)
		return n == "" || slices.ContainsFunc(known, func(k string) bool {
			return n == k || len(k) >= 5 && strings.Contains(n, k) || len(n) >= 5 && strings.Contains(k, n)
		})
	}
	for _, s := range list.Shows {
		k := shows.Slug(s.Producer)
		if k == "" || named[k] != "" || slices.Contains(keys, k) || slices.Contains(s.Types, "touring") || isKnown(s.Producer) ||
			slices.ContainsFunc(together.Split(s.Producer, -1), func(p string) bool { return core(p) != "" && isKnown(p) }) {
			continue
		}
		if len(keys) == mostNames {
			break
		}
		keys = append(keys, k)
		lines = append(lines, fmt.Sprintf("%s, for “%s”\n  %s", s.Producer, s.Title, cmp.Or(s.ShowURL, s.TicketURL)))
	}
	return keys, lines
}

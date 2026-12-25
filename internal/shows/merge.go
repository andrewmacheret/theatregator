package shows

import (
	"cmp"
	"slices"
	"strings"
)

type record struct {
	group string
	show  *Show
}

// Merge combines each group's shows into one list, with a show listed by several groups once.
func Merge(groups []Group, byGroup map[string][]*Show, same []Same) []*Show {
	var all []record
	venue := map[string]bool{}
	for _, g := range groups {
		venue[g.ID] = g.Kind == "venue"
		for _, s := range byGroup[g.ID] {
			all = append(all, record{g.ID, s})
		}
	}
	// A theatre group's own record comes before a venue's.
	slices.SortStableFunc(all, func(a, b record) int {
		return cmp.Compare(btoi(venue[a.group]), btoi(venue[b.group]))
	})

	var out []*Show
	used := map[*Show]bool{}
	take := func(title string, rs []record) {
		for _, r := range rs {
			used[r.show] = true
		}
		out = append(out, combine(title, rs))
	}
	for _, m := range same {
		var rs []record
		for _, id := range m.Shows {
			if i := slices.IndexFunc(all, func(r record) bool { return r.show.ID == id }); i >= 0 && !used[all[i].show] {
				rs = append(rs, all[i])
			}
		}
		if len(rs) > 0 {
			take(m.Title, rs)
		}
	}
	for i, r := range all {
		if used[r.show] {
			continue
		}
		rs := []record{r}
		for _, o := range all[i+1:] {
			if !used[o.show] && o.group != r.group && SameShow(r.show, o.show) {
				rs = append(rs, o)
			}
		}
		take("", rs)
	}
	for _, s := range out {
		addProducers(s, groups)
	}
	return out
}

// addProducers lists a show under each group its producer names, like Seattle Opera at McCaw Hall.
func addProducers(s *Show, groups []Group) {
	by := "-" + Slug(s.Producer) + "-"
	for _, g := range groups {
		if strings.Contains(by, "-"+Slug(g.Name)+"-") && !slices.Contains(s.Groups, g.ID) {
			s.Groups = append(s.Groups, g.ID)
		}
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SameShow reports whether two groups' records have the same title, overlapping dates and the same venue.
func SameShow(a, b *Show) bool {
	if Slug(a.Title) != Slug(b.Title) || a.Start == "" || b.Start == "" {
		return false
	}
	if a.Start > max(b.End, b.Start) || b.Start > max(a.End, a.Start) {
		return false
	}
	va, vb := venueKey(a.Venue), venueKey(b.Venue)
	return va != "" && vb != "" && (strings.Contains(va, vb) || strings.Contains(vb, va))
}

func venueKey(v string) string {
	v, _, _ = strings.Cut(v, ",")
	return strings.TrimPrefix(Slug(v), "the-")
}

func fill(to *string, from string) {
	if *to == "" {
		*to = from
	}
}

func combine(title string, rs []record) *Show {
	out := *rs[0].show
	out.SourceURLs, out.TitleSeen, out.Gone, out.Cancelled = nil, false, 0, false
	out.Groups, out.Sources, out.Types = nil, nil, nil
	var times []string
	parts, complete := 0, true
	best := rs[0].show
	for _, r := range rs {
		s := r.show
		if !slices.Contains(out.Groups, r.group) {
			out.Groups = append(out.Groups, r.group)
		}
		out.Sources = append(out.Sources, Source{r.group, s.SourceURLs})
		for _, t := range s.Types {
			if !slices.Contains(out.Types, t) {
				out.Types = append(out.Types, t)
			}
		}
		for _, f := range [][2]*string{
			{&out.Producer, &s.Producer}, {&out.Recurring, &s.Recurring}, {&out.Venue, &s.Venue}, {&out.City, &s.City}, {&out.Price, &s.Price},
			{&out.Description, &s.Description}, {&out.Image, &s.Image}, {&out.ShowURL, &s.ShowURL}, {&out.TicketURL, &s.TicketURL},
			{&out.PerformedBy, &s.PerformedBy}, {&out.ReadBy, &s.ReadBy},
		} {
			fill(f[0], *f[1])
		}
		if out.SoldOut == Unknown && s.SoldOut != Unknown {
			out.SoldOut, out.SoldOutEvidence, out.SoldOutPerformances = s.SoldOut, s.SoldOutEvidence, s.SoldOutPerformances
		}
		if s.Start != "" && (out.Start == "" || s.Start < out.Start) {
			out.Start = s.Start
		}
		out.End = max(out.End, s.End)
		if r.group == rs[0].group { // parts of one show
			parts++
			times = append(times, s.Performances...)
			complete = complete && s.PerformancesComplete
		}
		if !best.PerformancesComplete && (s.PerformancesComplete || len(s.Performances) > len(best.Performances)) {
			best = s
		}
	}
	if parts > 1 {
		slices.Sort(times)
		out.Performances, out.PerformancesComplete = slices.Compact(times), complete
	} else {
		out.Performances, out.PerformancesComplete = best.Performances, best.PerformancesComplete
	}
	if title != "" {
		out.Title, out.ID = title, rs[0].group+"--"+Slug(title)
	}
	return &out
}

// Sort puts shows in order of their next performance, with undated ones last.
func Sort(list []*Show, today string) {
	key := func(s *Show) string {
		if s.Start == "" && s.Recurring == "" {
			return "9999"
		}
		for _, p := range s.Performances {
			if p[:10] >= today {
				return p
			}
		}
		return max(s.Start, today)
	}
	slices.SortStableFunc(list, func(a, b *Show) int {
		return cmp.Or(cmp.Compare(key(a), key(b)), cmp.Compare(a.Title, b.Title))
	})
}

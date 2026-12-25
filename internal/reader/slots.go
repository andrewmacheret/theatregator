package reader

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andrewmacheret/seattle-shows/internal/dates"
	"github.com/andrewmacheret/seattle-shows/internal/page"
	"github.com/andrewmacheret/seattle-shows/internal/shows"
)

// Slot is one performance on a ticket page and whether there are tickets left.
type Slot struct {
	When    string // "2027-01-08T19:30"
	SoldOut bool
	Quote   string
	Event   string // the event's name, from event data
	Lines   []int  // the lines it came from
	Seller  bool   // read from a site that sells the tickets
}

var (
	soldOut = regexp.MustCompile(`(?i)\bsold[\s-]?out\b|\btickets? not available\b|\bno tickets (?:left|available|remaining)\b|\bjoin (?:the )?wait ?list\b`)
	onSale  = regexp.MustCompile(`(?i)^(?:buy|buy now|purchase|get tickets?|book now|tickets)$|\bbuy tickets?\b|\bpurchase$|\blimited seats\b`)
	// A mention of sold-out shows in general, not this one
	aboutSelling = regexp.MustCompile(`(?i)\b(?:if|when|once|often|usually|will|may|before (?:it|they)|previous(?:ly)?|every|are) (?:\w+ ){0,4}sold[\s-]?out\b|\b(?:run|season|production) sold[\s-]?out\b|\bsold[\s-]?out (?:run|in (?:19|20)\d\d|season|crowds?|houses?|audiences?)\b`)
	seeBelow     = regexp.MustCompile(`(?i)^\*\s*see below`)
	// Sites that sell tickets. Theatres' own sites often say everything is in stock.
	sellers    = regexp.MustCompile(`(?i)//(?:tickets?\.|[^/]*\b(?:arts-people|booktix|brownpapertickets|crowdwork|eventbrite|eventcartel|humanitix|luma|openspacevashon|simpletix|strangertickets|tickettailor|venuepilot|vbotickets)\.com)`)
	artsPeople = regexp.MustCompile(`//app\.arts-people\.com/.*[?&]show=`)
)

// A status counts for a performance listed at most this many lines above it.
const reach = 5

// Slots reads the performances on a ticket page: from event data, and from rows that give a date and
// time and then "Buy tickets", "Sold out" or similar.
func Slots(d *page.Doc, today time.Time) []Slot {
	seller := sellers.MatchString(d.URL)
	out := eventSlots(d, seller)
	var day time.Time
	when, at := "", -1
	var lines []int
	emit := func(sold bool, quote string, i int) {
		out = append(out, Slot{When: when, SoldOut: sold, Quote: quote, Seller: seller, Lines: append(slices.Clone(lines), i)})
		when = ""
	}
	box := artsPeople.MatchString(d.URL)
	for i, l := range d.Lines {
		if len(l) > 300 { // prose
			continue
		}
		if box && when != "" { // Arts People lists what's for sale, and marks what isn't
			emit(seeBelow.MatchString(l), l, i)
		}
		ms := dates.Find(l)
		if len(ms) == 1 && !ms[0].Through {
			if t, ok := ms[0].Resolve(today); ok {
				day, when, at, lines = t, "", i, []int{i}
			}
		} else if len(ms) > 1 {
			day, when = time.Time{}, "" // a range or a list isn't a row
			continue
		}
		if cs := dates.Clocks(l); len(cs) == 1 && !day.IsZero() && i-at <= 3 {
			for c := range cs {
				when = day.Format(time.DateOnly) + "T" + c
			}
			if at != i {
				lines = append(lines, i)
			}
			at = i
		}
		if when == "" {
			continue
		}
		switch {
		case i-at > reach:
			when = ""
		case soldOut.MatchString(l) && !aboutSelling.MatchString(l):
			emit(true, l, i)
			at = i
		case onSale.MatchString(l) && !box:
			emit(false, l, i)
			at = i
		}
	}
	return out
}

func eventSlots(d *page.Doc, seller bool) (out []Slot) {
	for _, e := range d.Events {
		when, ok := EventTime(e.Start)
		if !ok || len(e.Availability) == 0 {
			continue
		}
		gone := !slices.ContainsFunc(e.Availability, func(a string) bool { return a != "SoldOut" && a != "OutOfStock" })
		if gone || seller && slices.ContainsFunc(e.Availability, func(a string) bool { return a == "InStock" || a == "LimitedAvailability" }) {
			out = append(out, Slot{When: when, SoldOut: gone, Quote: "Event data says " + e.Availability[0], Event: e.Name, Seller: seller})
		}
	}
	return out
}

// EventTime converts an event's start to Seattle time. Without a zone it's already local.
func EventTime(s string) (string, bool) {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04:05-0700"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.In(dates.Seattle).Format("2006-01-02T15:04"), true
		}
	}
	if len(s) >= 16 {
		if t, err := time.Parse("2006-01-02T15:04", strings.Replace(s[:16], " ", "T", 1)); err == nil {
			return t.Format("2006-01-02T15:04"), true
		}
	}
	return "", false
}

// UpdateSoldOut sets a show's sold-out status from its pages and reports whether they said. own holds
// pages that are only about this show. On shared pages, only event data with the show's name counts.
func UpdateSoldOut(s *shows.Show, own, shared [][]Slot, now string) bool {
	status := map[string]Slot{}
	add := func(x Slot) {
		if x.When[:10] < s.Start || s.Last() != "" && x.When[:10] > s.Last() || x.When < now {
			return
		}
		if len(s.Performances) > 0 && !slices.Contains(s.Performances, x.When) {
			return
		}
		if had, ok := status[x.When]; !ok || x.SoldOut && !had.SoldOut {
			status[x.When] = x
		}
	}
	for _, page := range own {
		for _, x := range page {
			add(x)
		}
	}
	for _, page := range shared {
		for _, x := range page {
			if x.Event != "" && shows.Slug(x.Event) == shows.Slug(s.Title) {
				add(x)
			}
		}
	}
	if len(status) == 0 {
		return false
	}
	var sold []Slot
	seller := false
	left := map[string]bool{} // performances we know are still to come
	for _, p := range s.Performances {
		if p >= now {
			left[p] = true
		}
	}
	for w, x := range status {
		left[w] = true
		seller = seller || x.Seller
		if x.SoldOut {
			sold = append(sold, x)
		}
	}
	if len(sold) == 0 && len(status) == 1 && len(left) > 1 && !seller {
		return false // probably the show page's general "Buy tickets" button
	}
	slices.SortFunc(sold, func(a, b Slot) int { return cmp.Compare(a.When, b.When) })
	s.SoldOutPerformances = nil
	for _, x := range sold {
		s.SoldOutPerformances = append(s.SoldOutPerformances, x.When)
	}
	switch {
	case len(sold) == 0:
		s.SoldOut, s.SoldOutEvidence = shows.No, fmt.Sprintf("Tickets on sale for %d of %d dates", len(status), len(left))
	case len(sold) == len(left) && (s.PerformancesComplete || s.Start == s.End):
		s.SoldOut, s.SoldOutEvidence = shows.Yes, sold[0].Quote
	default:
		s.SoldOut, s.SoldOutEvidence = shows.Some, sold[0].Quote
	}
	return true
}

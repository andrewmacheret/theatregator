package reader

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewmacheret/seattle-shows/internal/dates"
	"github.com/andrewmacheret/seattle-shows/internal/page"
	"github.com/andrewmacheret/seattle-shows/internal/shows"
)

var today = time.Date(2026, 12, 24, 0, 0, 0, 0, dates.Seattle)

func TestSlots(t *testing.T) {
	for name, c := range map[string]struct {
		url, text, want string
	}{
		"date, time and button on their own lines": {"", `December 26, 2026
			10:00 am
			Buy Tickets
			2:00 pm
			Sold Out
			Only 81 Available
			December 27, 2026`, "2026-12-26T10:00 2026-12-26T14:00!"},
		"one line": {"", `Thursday, December 24, 2026 4:00PM , A Christmas Carol , , Tickets Not Available
			Saturday, December 26, 2026 2:00PM , A Christmas Carol , Buy tickets
			Thu. Dec 31st 2026, 9:00pm (21+) (sold out)`, "2026-12-24T16:00! 2026-12-26T14:00 2026-12-31T21:00!"},
		"Arts People": {"https://app.arts-people.com/index.php?show=1", `Please select a performance
			Sat, Jan 2nd, 2027 at 7:00 pm
			Sun, Jan 3rd, 2027 at 2:00 pm
			*See below
			Performances marked with a *See Below are SOLD OUT.`, "2027-01-02T19:00 2027-01-03T14:00!"},
		"not rows": {"", `Feb 5 - 20, 2027 at 7:30pm
			Buy Tickets
			January 9, 2027 at 7:30pm
			Tickets often sell out, so buy early. If the show is sold out, join us in the lobby.
			Our 2025 run sold out`, ""},
	} {
		d := &page.Doc{URL: c.url}
		for l := range strings.Lines(c.text) {
			d.Lines = append(d.Lines, strings.TrimSpace(l))
		}
		var got []string
		for _, s := range Slots(d, today) {
			w := s.When
			if s.SoldOut {
				w += "!"
			}
			got = append(got, w)
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s: got %q, want %q", name, g, c.want)
		}
	}
}

func TestUpdateSoldOut(t *testing.T) {
	const a, b = "2027-01-08T19:30", "2027-01-09T19:30"
	for _, c := range []struct {
		own, shared []Slot
		want        string
	}{
		{[]Slot{{When: a}, {When: b}}, nil, "no"},
		{[]Slot{{When: a, SoldOut: true}, {When: b}}, nil, "some"},
		{[]Slot{{When: a, SoldOut: true}, {When: b, SoldOut: true}}, nil, "yes"},
		{[]Slot{{When: a, SoldOut: true}}, nil, "some"}, // the other date isn't on the page
		{[]Slot{{When: "2027-03-01T19:30", SoldOut: true}}, nil, "unknown"},
		{nil, []Slot{{When: a, SoldOut: true, Event: "Another Show"}}, "unknown"},
		{nil, []Slot{{When: a, Event: "Hamlet", Seller: true}}, "no"},
		{[]Slot{{When: a}}, nil, "unknown"}, // one button isn't about every date
	} {
		s := &shows.Show{Title: "Hamlet", Start: "2027-01-08", End: "2027-01-09", Performances: []string{a, b}, PerformancesComplete: true, SoldOut: "unknown"}
		UpdateSoldOut(s, [][]Slot{c.own}, [][]Slot{c.shared}, "2026-12-24T12:00")
		if s.SoldOut != c.want {
			t.Errorf("%v %v: got %s, want %s", c.own, c.shared, s.SoldOut, c.want)
		}
	}
}

func TestEventTime(t *testing.T) {
	var got []string
	for _, s := range []string{"2027-01-09T03:30:00Z", "2027-01-08T19:30:00-08:00", "2027-01-08 19:30:00", "2027-01-08"} {
		w, ok := EventTime(s)
		got = append(got, fmt.Sprint(w, ok))
	}
	const at = "2027-01-08T19:30true"
	if !slices.Equal(got, []string{at, at, at, "false"}) {
		t.Error(got)
	}
}

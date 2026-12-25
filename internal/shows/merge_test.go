package shows

import (
	"slices"
	"strings"
	"testing"
)

func TestMerge(t *testing.T) {
	groups := []Group{{ID: "hall", Name: "The Hall", Kind: "venue"}, {ID: "troupe", Name: "The Troupe", Kind: "group"}, {ID: "opera", Name: "City Opera", Kind: "group"}}
	hamlet := func(start, end string) *Show {
		return &Show{Title: "Hamlet", Start: start, End: end, Venue: "The Hall, 1 Main St", SoldOut: Unknown, Types: []string{"play"}}
	}
	fest := func(title, day string) *Show {
		return &Show{Title: title, Start: day, End: day, Performances: []string{day + "T19:00"}, SoldOut: Unknown}
	}
	byGroup := map[string][]*Show{
		"hall":   {hamlet("2027-01-08", "2027-01-24"), hamlet("2027-06-01", "2027-06-02"), fest("Fest A", "2027-03-01"), fest("Fest B", "2027-03-02")},
		"troupe": {hamlet("2027-01-08", "2027-01-23")},
	}
	byGroup["hall"][0].SoldOut = Yes
	byGroup["hall"][1].Producer = "City Opera with Friends"
	for g, list := range byGroup {
		for i, s := range list {
			s.ID = NewID(g, s, list[:i])
		}
	}
	list := Merge(groups, byGroup, []Same{{Title: "Fest", Shows: []string{"hall--fest-a", "hall--fest-b"}}})
	Sort(list, "2026-12-24")
	var got []string
	for _, s := range list {
		got = append(got, strings.Join([]string{s.ID, s.End, s.SoldOut, strings.Join(s.Groups, "+")}, " "))
	}
	want := []string{"troupe--hamlet 2027-01-24 yes troupe+hall", "hall--fest 2027-03-02 unknown hall", "hall--hamlet-2027-06-01 2027-06-02 unknown hall+opera"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if n := len(list[1].Performances); n != 2 {
		t.Errorf("a show in two parts has %d performances", n)
	}
}

func TestSameShow(t *testing.T) {
	a := &Show{Title: "The Moors", Start: "2027-02-01", End: "2027-02-20", Venue: "12th Avenue Arts, 1620 12th Ave"}
	for _, c := range []struct {
		b    Show
		want bool
	}{
		{Show{Title: "The Moors!", Start: "2027-02-05", Venue: "12th Avenue Arts"}, true},
		{Show{Title: "The Moors", Start: "2027-03-05", End: "2027-03-20", Venue: "12th Avenue Arts"}, false},
		{Show{Title: "The Moors", Start: "2027-02-05", Venue: "Tacoma Little Theatre"}, false},
		{Show{Title: "The Moors", Start: "2027-02-05"}, false},
	} {
		if got := SameShow(a, &c.b); got != c.want {
			t.Errorf("%+v: got %v", c.b, got)
		}
	}
}

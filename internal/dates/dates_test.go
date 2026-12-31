package dates

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	for text, want := range map[string]string{
		"January 8 - 24, 2027":                     "2027-1-8 -2027-1-24",
		"Jan 8, 9, 10 & 15-17 at 7:30pm":           "0-1-8 0-1-9 0-1-10 0-1-15 -0-1-17",
		"Fri, Apr 9th, 2027 at 7:30 pm":            "2027-4-9T19:30",
		"Feb 5 – Mar 7, 2027":                      "0-2-5 2027-3-7",
		"Sat Jan 2 7:00 PM / Sun Jan 3 2 PM":       "0-1-2T19:0 0-1-3T14:0",
		"2027-01-15T19:00:00-08:00":                "2027-1-15T19:0",
		"12/26 and 1/9/27":                         "0-12-26 2027-1-9",
		"January 15, 7:30 pm":                      "0-1-15T19:30",
		"Dec 24, 2pm":                              "0-12-24T14:0",
		"14 February 2027":                         "2027-2-14",
		"Opens March 6 at noon, runs to 20 April.": "0-3-6 0-4-20",
		"All 45 may come at 7:30 for $10.25":       "",
	} {
		var got []string
		for _, m := range Find(text) {
			s := fmt.Sprintf("%d-%d-%d", m.Year, m.Month, m.Day)
			if m.Through {
				s = "-" + s
			}
			if m.Hour >= 0 {
				s += fmt.Sprintf("T%d:%d", m.Hour, m.Minute)
			}
			got = append(got, s)
		}
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%q: got %q, want %q", text, g, want)
		}
	}
}

func TestResolveYear(t *testing.T) {
	today := time.Date(2026, 12, 24, 0, 0, 0, 0, Seattle)
	for text, want := range map[string]string{
		"Jan 8":           "2027-01-08",
		"Nov 27":          "2026-11-27",
		"Dec 30":          "2026-12-30",
		"Fri, Jan 8":      "2027-01-08",
		"Thu, Jan 8":      "", // a Thursday in 2026, almost a year ago
		"January 8, 2026": "2026-01-08",
	} {
		got := ""
		if d, ok := Find(text)[0].Resolve(today); ok {
			got = d.Format(time.DateOnly)
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestPossible(t *testing.T) {
	today := time.Date(2026, 12, 31, 0, 0, 0, 0, Seattle)
	for text, want := range map[string]string{
		"November 1":       "2026-11-01 2027-11-01",
		"Mon, November 1":  "2027-11-01",
		"November 1, 2026": "2026-11-01",
		"May 6":            "2027-05-06",
		"February 30":      "",
	} {
		var got []string
		for _, d := range Find(text)[0].Possible(today) {
			got = append(got, d.Format(time.DateOnly))
		}
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%q: got %q, want %q", text, g, want)
		}
	}
}

func TestClocks(t *testing.T) {
	got := Clocks("Shows at 7 & 9:30pm, Sundays 2 p.m., school matinee 10:30, brunch at noon")
	for _, want := range []string{"19:00", "21:30", "14:00", "10:30", "12:00"} {
		if !got[want] {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if got["07:00"] || got["09:30"] {
		t.Errorf("read an evening time as morning: %v", got)
	}
}

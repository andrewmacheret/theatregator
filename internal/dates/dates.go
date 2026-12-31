// Package dates finds dates and times in text from theatre sites.
package dates

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the Lambda runtime has no time zone files
)

// Seattle is where every show is.
var Seattle = func() *time.Location {
	l, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		panic(err)
	}
	return l
}()

// Mention is a date in text. Year is 0, Hour is -1 and Weekday is -1 when the text doesn't say.
type Mention struct {
	Year, Month, Day int
	Hour, Minute     int
	Weekday          int
	Through          bool // the end of a range that starts at the mention before it
	Start, End       int  // where it is in the text
}

const (
	monthNames = `jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?`
	dayNames   = `(?:(sun|mon|tue|wed|thu|fri|sat)[a-z]*\.?,?\s+)?`
)

var (
	months   = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
	weekdays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

	monthDay = regexp.MustCompile(`(?i)\b` + dayNames + `(` + monthNames + `)\b\.?\s*(\d{1,2})(?:st|nd|rd|th)?\b`)
	dayMonth = regexp.MustCompile(`(?i)\b` + dayNames + `(\d{1,2})(?:st|nd|rd|th)?\s+(` + monthNames + `)\b\.?`)
	numeric  = regexp.MustCompile(`(?i)\b` + dayNames + `(\d{1,2})/(\d{1,2})(?:/(20\d\d|\d\d))?\b`)
	iso      = regexp.MustCompile(`\b(20\d\d)-?(\d\d)-?(\d\d)(?:[T ](\d\d):?(\d\d))?`)
	yearNext = regexp.MustCompile(`^,?\s*(20\d\d)\b`)
	moreDays = regexp.MustCompile(`(?i)^\s*(-|–|—|to|through|thru|&|and|,|\+)\s*(?:and\s+|&\s*)?(\d{1,2})(?:st|nd|rd|th)?\b`)
	timeNext = regexp.MustCompile(`(?i)^[\s,|•·@–-]*(?:at\s+)?(\d{1,2})(?::(\d\d))?\s*([ap])\.?\s?m\b`)
	notADay  = regexp.MustCompile(`(?i)^(?::\d\d|/\d|\s*[ap]\.?m\b)`)

	clock      = regexp.MustCompile(`(?i)\b(\d{1,2})(?::(\d\d))?\s*([ap])\.?\s?m\b`)
	clockPair  = regexp.MustCompile(`(?i)\b(\d{1,2})(?::(\d\d))?\s*(?:&|and|,|/|or|-|–)\s*\d{1,2}(?::\d\d)?\s*([ap])\.?\s?m\b`)
	clockPlain = regexp.MustCompile(`(?i)\b(\d{1,2}):(\d\d)\b(\s*[ap]\.?\s?m\b)?`)
	noon       = regexp.MustCompile(`(?i)\bnoon\b`)
)

func num(s string) int { n, _ := strconv.Atoi(s); return n }

func hour(h, m, half string) (int, int) {
	n := num(h) % 12
	if strings.EqualFold(half, "p") {
		n += 12
	}
	return n, num(m)
}

func index(names []string, s string) int {
	if len(s) < 3 {
		return -1
	}
	return slices.Index(names, strings.ToLower(s[:3]))
}

type finder struct {
	text string
	out  []Mention
}

func (f *finder) taken(a, b int) bool {
	return slices.ContainsFunc(f.out, func(m Mention) bool { return a < m.End && b > m.Start })
}

func (f *finder) add(m Mention) {
	if m.Month >= 1 && m.Month <= 12 && m.Day >= 1 && m.Day <= 31 && !f.taken(m.Start, m.End) {
		f.out = append(f.out, m)
	}
}

func (f *finder) group(m []int, i int) string {
	if m[2*i] < 0 {
		return ""
	}
	return f.text[m[2*i]:m[2*i+1]]
}

// addWithTail also reads the year or time after a date, and any more days that share its month.
func (f *finder) addWithTail(first Mention) {
	var days []Mention
	at := first.End
	for {
		rest := f.text[at:]
		if y := yearNext.FindStringSubmatchIndex(rest); y != nil {
			first.Year = num(rest[y[2]:y[3]])
			at += y[1]
			break
		}
		d := moreDays.FindStringSubmatchIndex(rest)
		if d == nil || notADay.MatchString(rest[d[1]:]) {
			break
		}
		through := !slices.Contains([]string{"&", "and", ",", "+"}, strings.ToLower(rest[d[2]:d[3]]))
		days = append(days, Mention{Month: first.Month, Day: num(rest[d[4]:d[5]]), Hour: -1, Weekday: -1, Through: through, Start: at + d[4], End: at + d[1]})
		at += d[1]
	}
	if len(days) == 0 {
		first.End = at
		if t := timeNext.FindStringSubmatch(f.text[at:]); t != nil {
			first.Hour, first.Minute = hour(t[1], t[2], t[3])
			first.End += len(t[0])
		}
	}
	f.add(first)
	for _, d := range days {
		d.Year = first.Year
		f.add(d)
	}
}

// Find returns every date in the text in order, including the later days of lists like "Jan 8, 9 & 15-17".
func Find(text string) []Mention {
	f := &finder{text: text}
	for _, m := range iso.FindAllStringSubmatchIndex(text, -1) {
		x := Mention{Year: num(f.group(m, 1)), Month: num(f.group(m, 2)), Day: num(f.group(m, 3)), Hour: -1, Weekday: -1, Start: m[0], End: m[1]}
		if h := f.group(m, 4); h != "" {
			x.Hour, x.Minute = num(h), num(f.group(m, 5))
		}
		f.add(x)
	}
	each := func(re *regexp.Regexp, month func([]int) int, day int) {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			if f.taken(m[0], m[1]) || notADay.MatchString(text[m[1]:]) {
				continue
			}
			x := Mention{Month: month(m), Day: num(f.group(m, day)), Hour: -1, Weekday: index(weekdays, f.group(m, 1)), Start: m[0], End: m[1]}
			if re == numeric {
				if x.Year = num(f.group(m, 4)); x.Year > 0 && x.Year < 100 {
					x.Year += 2000
				}
			}
			f.addWithTail(x)
		}
	}
	each(monthDay, func(m []int) int { return index(months, f.group(m, 2)) + 1 }, 3)
	each(dayMonth, func(m []int) int { return index(months, f.group(m, 3)) + 1 }, 2)
	each(numeric, func(m []int) int { return num(f.group(m, 2)) }, 3)
	slices.SortFunc(f.out, func(a, b Mention) int { return a.Start - b.Start })
	return f.out
}

// Clocks returns every time of day in the text as "15:04".
func Clocks(text string) map[string]bool {
	out := map[string]bool{}
	add := func(h, m int) { out[fmt.Sprintf("%02d:%02d", h, m)] = true }
	for _, re := range []*regexp.Regexp{clock, clockPair} { // a pair is "7 & 9:30pm"
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			add(hour(m[1], m[2], m[3]))
		}
	}
	for _, m := range clockPlain.FindAllStringSubmatch(text, -1) {
		if h := num(m[1]); m[3] == "" && h < 24 { // a bare 7:30 could be either half of the day
			add(h, num(m[2]))
			if h < 12 {
				add(h+12, num(m[2]))
			}
		}
	}
	if noon.MatchString(text) {
		add(12, 0)
	}
	return out
}

// Resolve picks the year for a date without one: from three months ago to 15 months from now,
// and on the named weekday if there is one.
func (m Mention) Resolve(today time.Time) (time.Time, bool) {
	if ts := m.Possible(today); len(ts) > 0 {
		return ts[0], true
	}
	return time.Time{}, false
}

// Possible lists every day a date could be, with the likeliest first. In December, "November 1" could be
// last month or next season.
func (m Mention) Possible(today time.Time) (out []time.Time) {
	years := []int{today.Year(), today.Year() + 1, today.Year() - 1}
	if m.Year > 0 {
		years = []int{m.Year}
	}
	for _, y := range years {
		t := time.Date(y, time.Month(m.Month), m.Day, max(m.Hour, 0), m.Minute, 0, 0, Seattle)
		if t.Day() != m.Day {
			continue
		}
		if m.Year > 0 {
			return []time.Time{t}
		}
		if (m.Weekday < 0 || int(t.Weekday()) == m.Weekday) && t.After(today.AddDate(0, -3, 0)) && t.Before(today.AddDate(0, 15, 0)) {
			out = append(out, t)
		}
	}
	return out
}

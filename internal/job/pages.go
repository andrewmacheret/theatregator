package job

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewmacheret/seattle-shows/internal/fetch"
	"github.com/andrewmacheret/seattle-shows/internal/page"
	"github.com/andrewmacheret/seattle-shows/internal/shows"
)

const (
	mostFound  = 5            // pages to find for one group
	deadFound  = 60           // days a page we found can fail before we forget it
	seasonEnds = time.October // when a season like 2026-27 is surely over
	mostOther  = 3            // words besides "2027 season" that a season page's name can have, like the group's name
)

var (
	seasonWord = regexp.MustCompile(`(?i)season(?:[^a-z]|$)`)
	showsWord  = regexp.MustCompile(`(?i)\b(?:shows|plays|productions|performances|mainstage|line-?up|series)\b`)
	notShows   = regexp.MustCompile(`(?i)past|previous|\bprior\b|\blast\b|archive|histor|ticket|subscri|\bpass(?:es)?\b|member|sponsor|brochure|donat|audition|submi|holiday|gala|\bcamps?\b|class|\bboard\b|report|curricul|\bguide\b|\bupdate`)
	usualWords = regexp.MustCompile(`(?i)\d+(?:st|nd|rd|th)?|season|shows?|\b(?:the|our|a|of|in|at|and|for|see|view|all|full|new|next|now|current|upcoming|coming|main|stage|on|overview|plays?|productions?|performances?|mainstage|line-?up|series|html?|php|aspx?)\b`)
	otherWord  = regexp.MustCompile(`[\pL'’]+`)

	listingName = regexp.MustCompile(`(?i)^(?:(?:our|the|all|current|upcoming|see|view|find)[ -])*(?:shows?|events?|calendar|performances?|productions?|plays|schedule|tickets|season|whats-on|what['’]?s on|now[ -]playing|upcoming|on[ -]?stage|mainstage)(?:[ -](?:and|&|calendar|tickets|events|shows))*$`)

	yearRange  = regexp.MustCompile(`(?:^|\D)20(\d\d)\D{0,3}(?:20)?(\d\d)(?:\D|$)`)
	shortRange = regexp.MustCompile(`(?:^|\D)(\d\d)[-–/](\d\d)(?:\D|$)`)
	oneYear    = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)(?:\D|$)`)
	numbered   = regexp.MustCompile(`(?i)season\D?(\d\d?)(?:\D|$)|\b(\d\d?)(?:st|nd|rd|th)\W+season`)
)

// lastYear is the year a season ends, from text like "2026-27 Season", "202627-season" or "season-2027".
// It's 0 if the text doesn't say. isRange is true if it gives both years.
func lastYear(s string) (year int, isRange bool) {
	for _, re := range []*regexp.Regexp{yearRange, shortRange} {
		if m := re.FindStringSubmatch(s); m != nil {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			if b == a+1 {
				return 2000 + b, true
			}
		}
	}
	for _, m := range oneYear.FindAllStringSubmatch(s, -1) {
		y, _ := strconv.Atoi(m[1])
		year = max(year, y)
	}
	return year, false
}

// isOver reports whether the season that ends in a year is over.
func isOver(year int, isRange bool, now time.Time) bool {
	return year != 0 && (year < now.Year() || isRange && year == now.Year() && now.Month() >= seasonEnds)
}

// seasonNumber is the number of a season that's counted instead of dated, like "Season 40", or 0.
func seasonNumber(s string) int {
	if _, isRange := lastYear(s); isRange {
		return 0
	}
	m := numbered.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1] + m[2])
	return n
}

func lastPart(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.Trim(path.Base(p.Path), "/.")
}

// listsSeason reports whether a link goes to a current or coming season's shows.
func listsSeason(l page.Link, now time.Time) bool {
	name := lastPart(l.URL)
	if notShows.MatchString(name) || notShows.MatchString(l.Text) || len(l.Text) > 60 {
		return false
	}
	year, isRange := lastYear(name)
	if year == 0 {
		year, isRange = lastYear(l.Text)
	}
	if isOver(year, isRange, now) {
		return false
	}
	return slices.ContainsFunc([]string{name, l.Text}, func(s string) bool {
		s = strings.NewReplacer("-", " ", "_", " ", ".", " ").Replace(s)
		other := len(otherWord.FindAllString(usualWords.ReplaceAllString(s, " "), -1))
		return other <= mostOther && (seasonWord.MatchString(s) || year != 0 && showsWord.MatchString(s)) ||
			other == 0 && isRange && yearRange.MatchString(s)
	})
}

// sameAddress is an address without the parts that don't change which page it is.
func sameAddress(u string) string {
	u, _, _ = strings.Cut(u, "#")
	_, u, _ = strings.Cut(u, "://")
	return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(u), "www."), "/")
}

// homePage is a group's home page, if we have a reason to read it and don't already.
func homePage(g *shows.Group) string {
	if len(g.Pages) == 0 || slices.ContainsFunc(g.Pages, func(u string) bool { return sameAddress(u) == sameAddress(g.URL) }) {
		return ""
	}
	if p, err := url.Parse(g.URL); err != nil || p.Host == "" || fetch.OffLimits(p.Hostname()) {
		return ""
	}
	return g.URL
}

// useFound adds the pages found on earlier runs to a group's own, and forgets those of past seasons.
func useFound(g *shows.Group, gs *GroupState, c clock) {
	for u := range gs.Found {
		year, isRange := lastYear(lastPart(u))
		p := gs.Pages[u]
		if isOver(year, isRange, c.Time) || p != nil && p.Bad != "" && p.Bad <= c.daysAgo(deadFound) || slices.Contains(g.Pages, u) {
			delete(gs.Found, u)
			continue
		}
		g.Pages = append(g.Pages, u)
	}
	slices.Sort(g.Pages)
}

// findPages looks for pages that a group started listing its shows on, like next season's, and adds them.
func findPages(g *shows.Group, gs *GroupState, pages map[string]fetched, c clock) (found []string) {
	have := map[string]bool{}
	newest := 0
	for _, u := range append(groupURLs(g, gs, c.Today), g.URL) {
		have[sameAddress(address(u, c.Time))] = true
		if d := pages[u].Doc; d != nil {
			have[sameAddress(d.URL)] = true
			for _, l := range d.Links {
				newest = max(newest, seasonNumber(lastPart(l.URL)), seasonNumber(l.Text))
			}
		}
	}
	isNew := g.Unread && gs.LastRead == ""
	for _, u := range append(slices.Clone(g.Pages), g.URL) {
		d := pages[u].Doc
		if d == nil {
			continue
		}
		mine := siteLinks(d)
		for _, l := range d.Links {
			to, _, _ := strings.Cut(l.URL, "#")
			if len(gs.Found) >= mostFound || have[sameAddress(to)] || !slices.Contains(mine, to) {
				continue
			}
			if n := max(seasonNumber(lastPart(l.URL)), seasonNumber(l.Text)); n != 0 && n < newest {
				continue
			}
			if !listsSeason(l, c.Time) && !(isNew && (listingName.MatchString(lastPart(to)) || listingName.MatchString(l.Text))) {
				continue
			}
			have[sameAddress(to)] = true
			if gs.Found == nil {
				gs.Found = map[string]string{}
			}
			gs.Found[to] = c.Today
			gs.Pages[to] = &PageState{New: true}
			found = append(found, to)
		}
	}
	g.Pages = append(g.Pages, found...)
	return found
}

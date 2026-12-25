// Package shows holds the show records, the groups we watch, and the rules for merging them.
package shows

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	Unknown = "unknown"
	No      = "no"
	Some    = "some"
	Yes     = "yes"
)

type Source struct {
	Group string   `json:"group"`
	URLs  []string `json:"urls"`
}

// Show is one production. Dates are "2027-01-08" and performances "2027-01-08T19:30", in Seattle time.
type Show struct {
	ID                   string   `json:"id"`
	Title                string   `json:"title"`
	Producer             string   `json:"producer,omitempty"`
	Start                string   `json:"start,omitempty"`
	End                  string   `json:"end,omitempty"`
	Performances         []string `json:"performances,omitempty"`
	PerformancesComplete bool     `json:"performances_complete,omitempty"`
	Recurring            string   `json:"recurring,omitempty"`
	Venue                string   `json:"venue,omitempty"`
	City                 string   `json:"city,omitempty"`
	Price                string   `json:"price,omitempty"`
	Description          string   `json:"description,omitempty"`
	Image                string   `json:"image,omitempty"`
	ShowURL              string   `json:"show_url,omitempty"`
	TicketURL            string   `json:"ticket_url,omitempty"`
	SoldOut              string   `json:"sold_out"`
	SoldOutEvidence      string   `json:"sold_out_evidence,omitempty"`
	SoldOutPerformances  []string `json:"sold_out_performances,omitempty"`
	Types                []string `json:"types"`
	PerformedBy          string   `json:"performed_by,omitempty"`
	ReadBy               string   `json:"read_by,omitempty"` // the AI model that read it, if one did

	// Only on a group's own record
	SourceURLs []string `json:"source_urls,omitempty"`
	TitleSeen  bool     `json:"title_seen,omitempty"` // the title was on one of its pages
	Gone       int      `json:"gone,omitempty"`       // runs in a row since it was
	Cancelled  bool     `json:"cancelled,omitempty"`

	// Only on a merged record
	Groups  []string `json:"groups,omitempty"`
	Venues  []string `json:"venues,omitempty"` // ids of the venues we know
	Towns   []string `json:"towns,omitempty"`  // where it is when we don't
	Sources []Source `json:"sources,omitempty"`
	Poster  string   `json:"poster,omitempty"`
	Checked string   `json:"checked,omitempty"` // the last day all its pages could be read
}

// Last is the last day the show is known to run, or "" if it's open-ended.
func (s *Show) Last() string {
	if s.End == "" && s.Recurring != "" {
		return ""
	}
	last := s.End
	if n := len(s.Performances); n > 0 {
		last = max(last, s.Performances[n-1][:10])
	}
	if last == "" {
		last = s.Start
	}
	return last
}

// Over reports whether the show ended before the day given.
func (s *Show) Over(today string) bool { return s.Last() != "" && s.Last() < today }

type Group struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	City   string   `json:"city,omitempty"`
	URL    string   `json:"url,omitempty"`
	Kind   string   `json:"kind"`
	Tags   []string `json:"tags"`
	Note   string   `json:"note,omitempty"`
	Hints  string   `json:"hints,omitempty"`  // what to know when reading its pages
	Pages  []string `json:"pages,omitempty"`  // where it lists its shows
	Shows  []*Show  `json:"shows,omitempty"`  // the shows we start with
	Unread bool     `json:"unread,omitempty"` // added since the first list, so the job has to find its shows
	Events string   `json:"events,omitempty"` // its pages list every show in event data, all of this type, so the AI isn't needed
}

// Same is a show that several groups list, or one group lists in parts. The first is the main record.
type Same struct {
	Title string   `json:"title,omitempty"`
	Shows []string `json:"shows"`
}

type Seed struct {
	Groups []Group             `json:"groups"`
	Same   []Same              `json:"same"`
	Types  map[string][]string `json:"types"` // corrections, by show id
}

//go:embed seed.json
var seedJSON []byte

func LoadSeed() (*Seed, error) {
	s := &Seed{}
	if err := json.Unmarshal(seedJSON, s); err != nil {
		return nil, err
	}
	s.Fill()
	return s, nil
}

// Fill completes groups that were added with just a name and an address.
func (s *Seed) Fill() {
	for i := range s.Groups {
		g := &s.Groups[i]
		if !g.Unread {
			continue
		}
		if g.ID == "" {
			g.ID = Slug(g.Name)
		}
		if g.Kind == "" {
			g.Kind = "group"
		}
		if len(g.Pages) == 0 && g.URL != "" {
			g.Pages = []string{g.URL}
		}
	}
}

var (
	apostrophes = regexp.MustCompile(`['’]`)
	notWord     = regexp.MustCompile(`[^a-z0-9]+`)
)

// Slug is the lower-case ASCII form of a title.
func Slug(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFKD.String(s))
	return strings.Trim(notWord.ReplaceAllString(apostrophes.ReplaceAllString(strings.ToLower(s), ""), "-"), "-")
}

// NewID makes an id for a show that none of the group's shows have.
func NewID(group string, s *Show, have []*Show) string {
	base := group + "--" + Slug(s.Title)
	taken := func(id string) bool {
		return slices.ContainsFunc(have, func(o *Show) bool { return o != s && o.ID == id })
	}
	id := base
	if taken(id) {
		id = strings.TrimSuffix(base+"-"+s.Start, "-")
	}
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

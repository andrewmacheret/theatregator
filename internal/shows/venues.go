package shows

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Venue is a building where shows happen. Groups put shows on, and one can use many venues.
type Venue struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	City    string   `json:"city"`
	Address string   `json:"address"`
	Lat     float64  `json:"lat"`
	Lon     float64  `json:"lon"`
	Also    []string `json:"also,omitempty"` // other names for it, and for its stages
	Home    string   `json:"home,omitempty"` // the group whose shows are here unless they say otherwise
}

// Town is where a show is when we don't know its venue.
type Town struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// Map finds the places that shows name.
type Map struct {
	Venues []Venue `json:"venues"`
	Towns  []Town  `json:"towns"`
}

//go:embed venues.json
var venuesJSON []byte

func LoadMap() (*Map, error) {
	m := &Map{}
	return m, json.Unmarshal(venuesJSON, m)
}

// A note like "(encore Feb 20 at ...)" isn't part of a venue's name.
var venueNote = regexp.MustCompile(`\s*\([^)]*\)`)

func placeKey(s string) string { return "-" + strings.TrimPrefix(Slug(s), "the-") + "-" }

// find returns the venue with the longest name in the text. A one-word name has to start it.
func (m *Map) find(text string) *Venue {
	key := placeKey(venueNote.ReplaceAllString(text, ""))
	var best *Venue
	size := 0
	for i := range m.Venues {
		v := &m.Venues[i]
		for _, name := range append([]string{v.Name}, v.Also...) {
			k := placeKey(name)
			if len(k) <= size || !strings.Contains(key, k) || strings.Count(k, "-") == 2 && !strings.HasPrefix(key, k) {
				continue
			}
			best, size = v, len(k)
		}
	}
	return best
}

// Locate sets a merged show's venues, or its towns when we don't know the venue. It returns the
// venue names that aren't on the map.
func (m *Map) Locate(s *Show, groups []Group) (unknown []string) {
	s.Venues, s.Towns = nil, nil
	for _, name := range strings.Split(s.Venue, ";") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if v := m.find(name); v == nil {
			unknown = append(unknown, name)
		} else if !slices.Contains(s.Venues, v.ID) {
			s.Venues = append(s.Venues, v.ID)
		}
	}
	if s.Venue == "" {
		for _, v := range m.Venues {
			if v.Home != "" && slices.Contains(s.Groups, v.Home) {
				s.Venues = append(s.Venues, v.ID)
				break
			}
		}
	}
	if len(s.Venues) > 0 && len(unknown) == 0 {
		return nil
	}
	city := s.City
	if city == "" {
		for _, g := range groups {
			if slices.Contains(s.Groups, g.ID) {
				city += " " + g.City
			}
		}
	}
	for _, t := range m.Towns {
		if strings.Contains(placeKey(city), placeKey(t.Name)) {
			s.Towns = append(s.Towns, t.Name)
		}
	}
	return unknown
}

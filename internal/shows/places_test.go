package shows

import (
	"slices"
	"testing"
)

func TestMap(t *testing.T) {
	m, err := LoadMap()
	if err != nil {
		t.Fatal(err)
	}
	seed, err := LoadSeed()
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]bool{}
	for _, g := range seed.Groups {
		groups[g.ID] = true
	}
	ids := map[string]bool{}
	for _, v := range m.Venues {
		if ids[v.ID] || v.Home != "" && !groups[v.Home] {
			t.Errorf("%s is listed twice, or its home isn't a group", v.ID)
		}
		ids[v.ID] = true
		if v.Lat < 46.9 || v.Lat > 48.3 || v.Lon < -123.2 || v.Lon > -121.5 {
			t.Errorf("%s isn't near Seattle", v.Name)
		}
	}
	for _, c := range []struct {
		venue, city string
		groups      []string
		at, towns   []string
		unknown     int
	}{
		{venue: "The Paramount Theatre", at: []string{"paramount-theatre"}},
		{venue: "Neptune Theatre (all ages)", city: "Seattle", at: []string{"neptune-theatre"}},
		{venue: "Edmonds Center for the Arts; Moore Theatre", at: []string{"edmonds-center-for-the-arts", "moore-theatre"}},
		{groups: []string{"taproot-theatre"}, at: []string{"taproot-theatre"}},
		{venue: "Somebody's Barn", city: "Vashon", towns: []string{"Vashon"}, unknown: 1},
	} {
		s := &Show{Venue: c.venue, City: c.city, Groups: c.groups}
		unknown := m.Locate(s, seed.Groups)
		if !slices.Equal(s.Venues, c.at) || !slices.Equal(s.Towns, c.towns) || len(unknown) != c.unknown {
			t.Errorf("%q %v is at %v %v, unknown %v", c.venue, c.groups, s.Venues, s.Towns, unknown)
		}
	}
}

func TestSetTypes(t *testing.T) {
	for _, c := range [][2][]string{
		{{"sketch", "comedy"}, {"comedy"}},
		{{"other", "play"}, {"play"}},
		{{"family"}, {"family", "other"}},
		{{"made-up"}, {"other"}},
	} {
		s := &Show{}
		if s.SetTypes(c[0]); !slices.Equal(s.Types, c[1]) {
			t.Errorf("%v became %v", c[0], s.Types)
		}
	}
}

package job

import (
	"slices"
	"strings"
	"testing"

	"github.com/andrewmacheret/theatregator/internal/page"
	"github.com/andrewmacheret/theatregator/internal/shows"
	"github.com/andrewmacheret/theatregator/internal/store"
)

func TestReadEvents(t *testing.T) {
	s := newSite(titled("Kept"))
	s.group.Events, s.group.City = "comedy", "Seattle"
	event := func(name, start string) string {
		return `{"@type":"Event","name":"` + name + `","startDate":"` + start + `","description":"<p>Very funny</p><p>All shows are 21+ with valid ID.</p>"}`
	}
	visit := func(events string) {
		d, err := page.Parse(listing, "text/html", []byte(`<title>The Troupe</title>`+strings.Join([]string{"<p>One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten"}, "</p><p>")+`</p><script type="application/ld+json">[`+events+`]</script>`))
		if err != nil {
			t.Fatal(err)
		}
		s.problems = map[string]string{}
		c := &checker{clock: newClock(noon.AddDate(0, 0, s.day)), pages: map[string]fetched{listing: {Doc: d}}, problems: s.problems, log: t.Logf}
		s.day++
		c.check(s.group, s.state)
	}

	visit("")
	if got := s.shown(); !slices.Equal(got, []string{"Kept"}) || len(s.problems) != 1 {
		t.Errorf("a page with no events left %v, problems %v", got, s.problems)
	}

	visit(event("Ann Example", "2026-12-28T19:00:00") + "," + event("Ann Example", "2026-12-27T19:00:00") + "," +
		event("Ann Example", "2027-03-01T19:00:00") + "," + event("Open Mic Night", "2026-12-28T19:00:00") + "," +
		event("CLOSED for the holiday", "2026-12-29T19:00:00") + "," + event("Drag Brunch - $5 TICKETS!", "2027-01-03T12:00:00") + "," +
		event("Last Week", "2026-12-18T19:00:00"))
	if got := s.shown(); !slices.Equal(got, []string{"Ann Example", "Ann Example", "Drag Brunch"}) {
		t.Fatalf("read %v", got)
	}
	ann, drag := s.state.Shows[0], s.state.Shows[2]
	if ann.Start != "2026-12-27" || ann.End != "2026-12-28" || ann.Description != "Very funny" || !slices.Equal(ann.Types, []string{"comedy"}) || !slices.Equal(drag.Types, []string{"cabaret"}) {
		t.Errorf("read %+v and %+v", ann, drag)
	}

	id := ann.ID
	s.day = 4
	visit(event("Ann Example", "2026-12-28T19:00:00"))
	if ann = s.state.Shows[0]; ann.ID != id || ann.Start != "2026-12-27" {
		t.Errorf("after its first night it's %+v", ann)
	}
}

func TestSeedAdditions(t *testing.T) {
	files := store.Folder(t.TempDir())
	old := titled("Hamlet", "Dropped")
	old[0].End, old[0].Types = "", []string{"other"}
	if err := saveState(files, &State{Groups: map[string]*GroupState{"troupe": {Shows: old[:1], Seeded: []string{old[1].ID}}}}); err != nil {
		t.Fatal(err)
	}
	seed := &shows.Seed{
		Groups: []shows.Group{{ID: "troupe", Shows: titled("Hamlet", "Dropped", "New")}},
		Types:  map[string][]string{"troupe--hamlet": {"opera"}},
	}
	st, err := loadState(files, seed)
	if err != nil {
		t.Fatal(err)
	}
	got := st.Groups["troupe"].Shows
	if len(got) != 2 || got[1].Title != "New" || got[0].End != "2027-01-24" || !slices.Equal(got[0].Types, []string{"opera"}) {
		t.Errorf("the seed made %+v", got)
	}
}

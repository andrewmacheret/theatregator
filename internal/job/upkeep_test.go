package job

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewmacheret/seattle-shows/internal/fetch"
	"github.com/andrewmacheret/seattle-shows/internal/gemini"
	"github.com/andrewmacheret/seattle-shows/internal/page"
	"github.com/andrewmacheret/seattle-shows/internal/shows"
	"github.com/andrewmacheret/seattle-shows/internal/store"
)

func TestListsSeason(t *testing.T) {
	for _, tt := range []struct {
		url, text string
		want      bool
	}{
		{"/2027-28-season", "", true},
		{"/plays/202728-season", "Plays", true},
		{"/27-28-season/", "Now playing", true},
		{"/season-24", "Season 24", true},
		{"/mainstage", "2027–2028", true},
		{"/shows-2027", "", true},
		{"/20272028", "2027/2028", true},
		{"/troupe-chorus-current-season/", "", true},
		{"/2025-season", "", false},
		{"/season/1998", "Season 1998", false},
		{"/season-1", "Last Season - 2027", false},
		{"/hamlet", "2027-28 Digital_1080x1080 Hamlet", false},
		{"/2026-27-impact-report", "", false},
		{"/seasonal-gifts", "Seasonal gifts", false},
		{"/plays/past-seasons", "Past seasons", false},
		{"/plays/202728-season/amadeus", "Amadeus", false},
		{"/season-tickets", "Season Tickets", false},
		{"/subscribe", "2027-28 Season Subscriptions", false},
		{"/amadeus-2027", "Amadeus", false},
		{"/our-story", "Since 1998", false},
	} {
		if got := listsSeason(page.Link{URL: "https://troupe.org" + tt.url, Text: tt.text}, noon.AddDate(2027-noon.Year(), 0, 0)); got != tt.want {
			t.Errorf("%s %q: got %v, want %v", tt.url, tt.text, got, tt.want)
		}
	}
}

// TestUpkeep runs the whole job while a group moves to a new season's page, another goes quiet, and
// one is added with just its name and address.
func TestUpkeep(t *testing.T) {
	const old, next, home = "https://troupe.org/2026-27-season", "https://troupe.org/2027-28-season", "https://troupe.org/"
	const newHome, newShows = "https://improv.example/", "https://improv.example/shows"
	filler := "<p>One<p>Two<p>Three<p>Join us"
	site := map[string]string{
		home: filler + `<a href="/2026-27-season">This season</a>`, old: "<p>Hamlet<p>January 8 - 24, 2027" + filler,
		newHome: filler + `<a href="/shows">Shows</a><a href="/faq">FAQ</a>`, newShows: "<p>Whose Line<p>May 7 - 9, 2027" + filler,
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"models":[{"name":"models/gemini-9-flash","supportedGenerationMethods":["generateContent"]}]}`)
			return
		}
		var q strings.Builder
		var body any
		json.NewDecoder(r.Body).Decode(&body)
		fmt.Fprint(&q, body)
		reply := `{"shows":[]}`
		switch {
		case strings.Contains(q.String(), "+ Macbeth"):
			reply = `{"shows":[{"title":"Macbeth","start":"2027-10-01","end":"2027-10-24","producer":"Rainy City Clowns and Friends","page":1}]}`
		case strings.Contains(q.String(), "+ Whose Line"):
			reply = `{"shows":[{"title":"Whose Line","start":"2027-05-07","end":"2027-05-09","page":1}]}`
		}
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": reply}}}}}})
	}))
	defer api.Close()

	files, public := store.Folder(t.TempDir()), store.Folder(t.TempDir())
	run := func(day string) (titles, mail []string) {
		t.Helper()
		now, err := time.ParseInLocation(time.DateOnly, day, noon.Location())
		if err != nil {
			t.Fatal(err)
		}
		seed := &shows.Seed{Groups: []shows.Group{
			{ID: "troupe", Name: "The Troupe", Kind: "group", URL: home, Pages: []string{old}, Shows: titled("Hamlet")},
			{Name: "Eastside Improv", URL: newHome, Unread: true},
		}}
		seed.Groups[0].Shows[0].SourceURLs = []string{old}
		seed.Fill()
		j := &Job{
			Seed: seed, State: files, Public: public, NoPosters: true, Log: t.Logf, Now: func() time.Time { return now },
			AI:   &gemini.Client{Limit: 10, Store: files, Now: func() time.Time { return now }, Log: t.Logf, URL: api.URL},
			Mail: func(subject, body string) error { mail = append(mail, subject+"\n"+body); return nil },
			Fetch: func(u string) (*fetch.Page, error) {
				if b, ok := site[u]; ok {
					return &fetch.Page{URL: u, Final: u, Status: 200, Type: "text/html", Body: []byte(b)}, nil
				}
				return &fetch.Page{URL: u, Final: u, Status: 404}, nil
			},
		}
		if err := j.Run(); err != nil {
			t.Fatal(err)
		}
		b, _ := public.Get("shows.json")
		list := &List{}
		if err := json.Unmarshal(b, list); err != nil {
			t.Fatal(err)
		}
		for _, s := range list.Shows {
			titles = append(titles, s.Title)
		}
		return titles, mail
	}
	expect := func(what string, got []string, want ...string) {
		t.Helper()
		ok := len(got) == len(want)
		for i := range want {
			ok = ok && strings.Contains(got[i], want[i])
		}
		if !ok {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}

	titles, mail := run("2026-12-24")
	expect("a new group's shows", titles, "Hamlet", "Whose Line")
	expect("the first summary", mail, "Seattle Shows: December 2026 summary")
	expect("no second summary", second(run("2026-12-25")))

	site[home] += `<a href="/2027-28-season">Next season</a>`
	site[next] = "<p>Macbeth<p>October 1 - 24, 2027" + filler
	titles, mail = run("2027-01-20")
	expect("next season", titles, "Hamlet", "Whose Line", "Macbeth")
	expect("the January summary", mail, "POSSIBLE NEW GROUPS (1)")
	for _, want := range []string{"Rainy City Clowns", "The Troupe: " + next, "gemini-9-flash 1"} {
		if !strings.Contains(mail[0], want) {
			t.Errorf("the summary doesn't mention %q: %s", want, mail[0])
		}
	}

	delete(site, old)
	for _, day := range []string{"2027-01-28", "2027-01-29", "2027-02-15"} {
		_, mail = run(day)
		for _, m := range mail {
			if strings.Contains(m, old) || strings.Contains(m, "Rainy City") {
				t.Errorf("%s: a page that was replaced, or a repeated name: %s", day, m)
			}
		}
	}

	_, mail = run("2027-07-01")
	expect("the July summary", mail, "GONE QUIET (1)")
	if !strings.Contains(mail[0], "Eastside Improv: no shows since 2027-02-15") {
		t.Error(mail[0])
	}
	_, mail = run("2027-08-01")
	expect("the August summary", mail, "Still quiet from earlier summaries: Eastside Improv.")
	if slices.ContainsFunc(mail, func(m string) bool { return strings.Contains(m, "GONE QUIET") }) {
		t.Error("said it's quiet twice")
	}
}

func second[A, B any](_ A, b B) B { return b }

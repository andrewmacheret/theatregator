package job

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewmacheret/theatregator/internal/dates"
	"github.com/andrewmacheret/theatregator/internal/fetch"
	"github.com/andrewmacheret/theatregator/internal/gemini"
	"github.com/andrewmacheret/theatregator/internal/page"
	"github.com/andrewmacheret/theatregator/internal/shows"
	"github.com/andrewmacheret/theatregator/internal/store"
)

const listing = "https://troupe.org/shows"

var noon = time.Date(2026, 12, 24, 12, 0, 0, 0, dates.Seattle)

func titled(titles ...string) []*shows.Show {
	var out []*shows.Show
	for _, t := range titles {
		out = append(out, &shows.Show{
			ID: "troupe--" + shows.Slug(t), Title: t, Start: "2027-01-08", End: "2027-01-24",
			SoldOut: shows.Unknown, Types: []string{"play"}, SourceURLs: []string{listing},
		})
	}
	return out
}

// site is a group with one page, checked once a day.
type site struct {
	group    *shows.Group
	state    *GroupState
	day      int
	problems map[string]string
}

func newSite(list []*shows.Show) *site {
	return &site{
		group: &shows.Group{ID: "troupe", Name: "The Troupe", Kind: "group", Pages: []string{listing}},
		state: &GroupState{Shows: list, Pages: map[string]*PageState{}},
	}
}

// visit checks the page a day after the last visit. No lines means it didn't load.
func (s *site) visit(t *testing.T, lines ...string) []change {
	t.Helper()
	f := fetched{Err: "timeout"}
	if len(lines) > 0 {
		f = fetched{Doc: parse(t, lines...)}
	}
	return s.check(t, f)
}

func (s *site) check(t *testing.T, f fetched) []change {
	s.problems = map[string]string{}
	c := &checker{clock: newClock(noon.AddDate(0, 0, s.day)), pages: map[string]fetched{listing: f}, problems: s.problems, log: t.Logf}
	s.day++
	return c.check(s.group, s.state)
}

func (s *site) shown() (out []string) {
	for _, x := range s.state.Shows {
		if !hidden(x) {
			out = append(out, x.Title)
		}
	}
	return out
}

func parse(t *testing.T, lines ...string) *page.Doc {
	t.Helper()
	d, err := page.Parse(listing, "text/html", []byte("<title>The Troupe</title><p>"+strings.Join(lines, "</p><p>")+"</p>"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestChanges(t *testing.T) {
	base := []string{"Hamlet", "January 8 - 24, 2027", "Tickets $25", "Our season", "Join us"}
	for _, tt := range []struct {
		name  string
		lines []string
		want  bool
	}{
		{"nothing", base, false},
		{"another order", []string{"Join us", "Our season", "Tickets $25", "January 8 - 24, 2027", "Hamlet"}, false},
		{"words only", append(slices.Clone(base), "Meet the cast"), false},
		{"a past date", append(slices.Clone(base), "Posted December 1, 2026"), false},
		{"a new date", append(slices.Clone(base), "Macbeth, March 5 - 20, 2027"), true},
		{"a new price", append(slices.Clone(base), "Students $10"), true},
		{"sold out", append(slices.Clone(base), "This show is sold out"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSite(titled("Hamlet"))
			if ch := s.visit(t, base...); len(ch) > 0 {
				t.Fatal("the first visit has nothing to compare with")
			}
			for range 2 { // news waits until it's read
				if got := len(s.visit(t, tt.lines...)) > 0; got != tt.want {
					t.Errorf("got news %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestGone(t *testing.T) {
	filler := []string{"January 8 - 24, 2027", "Tickets", "Our season", "Join us", "Donate"}
	with := func(titles ...string) []string { return append(titles, filler...) }

	t.Run("one show leaves and returns", func(t *testing.T) {
		s := newSite(titled("Hamlet", "Macbeth"))
		for i, step := range []struct {
			lines []string
			want  []string
		}{
			{with("Hamlet", "Macbeth"), []string{"Hamlet", "Macbeth"}},
			{with("Hamlet"), []string{"Hamlet", "Macbeth"}},
			{nil, []string{"Hamlet", "Macbeth"}}, // an unreadable page says nothing
			{with("Hamlet"), []string{"Hamlet"}},
			{with("Hamlet", "Macbeth"), []string{"Hamlet", "Macbeth"}},
		} {
			s.visit(t, step.lines...)
			if got := s.shown(); !slices.Equal(got, step.want) {
				t.Errorf("day %d: got %q, want %q", i, got, step.want)
			}
		}
	})
	t.Run("a title that was never on the page", func(t *testing.T) {
		s := newSite(titled("Hamlet", "Macbeth"))
		for range 3 {
			s.visit(t, with("Hamlet")...)
		}
		if n := len(s.shown()); n != 2 {
			t.Errorf("%d shows left", n)
		}
	})
	t.Run("most shows leave at once", func(t *testing.T) {
		s := newSite(titled("Hamlet", "Macbeth", "Othello", "Lear"))
		s.visit(t, with("Hamlet", "Macbeth", "Othello", "Lear")...)
		for range 3 {
			s.visit(t, with("Hamlet")...)
		}
		if n := len(s.shown()); n != 4 || s.problems["gone troupe"] == "" {
			t.Errorf("%d shows left, problems %q", n, s.problems)
		}
	})
}

// TestOutage has every page say it doesn't exist, then come back or stay away.
func TestOutage(t *testing.T) {
	full := []string{"Hamlet", "Macbeth", "Othello", "January 8 - 24, 2027", "Tickets", "Join us"}
	for _, titles := range [][]string{{"Hamlet"}, {"Hamlet", "Macbeth", "Othello"}} {
		s := newSite(titled(titles...))
		down := func(days int) {
			t.Helper()
			for day := range days {
				s.check(t, fetched{Err: "the page is gone", Missing: true})
				if got, want := len(s.problems) > 0, day >= badDays; got != want {
					t.Errorf("%d shows, day %d of an outage: problems %q", len(titles), day, s.problems)
				}
				if day < badDays && len(s.shown()) != len(titles) {
					t.Errorf("%d shows, day %d of an outage: only %q left", len(titles), day, s.shown())
				}
			}
		}
		s.visit(t, full...)
		down(badDays)
		s.visit(t, full...)
		if len(s.problems) > 0 || len(s.shown()) != len(titles) {
			t.Errorf("after the outage: %q, problems %q", s.shown(), s.problems)
		}
		down(badDays + 2)
	}
}

func TestLostRows(t *testing.T) {
	const feed = "https://troupe.org/feed"
	at := func(times ...string) *page.Doc {
		d := &page.Doc{URL: feed, Feed: true}
		for _, w := range times {
			d.Events = append(d.Events, page.Event{Name: "Improv", Start: w})
		}
		return d
	}
	rows := []string{"2026-12-30T19:30", "2026-12-30T20:00", "2026-12-30T21:30"}
	for _, tt := range []struct {
		name string
		feed *page.Doc
		want bool
	}{
		{"no feed", nil, true},
		{"the feed has them", at("2026-12-30 19:30:00", "2026-12-30 20:00:00", "2026-12-30 21:30:00"), true},
		{"the feed never had two of them", at("2026-12-30 20:00:00", "2027-01-02 19:30:00"), false},
		{"the feed ends before them", at("2026-12-26 20:00:00"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := &shows.Group{ID: "troupe", Name: "The Troupe", Pages: []string{listing, feed}}
			c := &checker{clock: newClock(noon), pages: map[string]fetched{feed: {Doc: tt.feed}}, problems: map[string]string{}}
			p := &PageState{Rows: rows}
			for range 2 {
				c.countRows(g, listing, p, nil)
			}
			if got := len(c.problems) > 0; got != tt.want {
				t.Errorf("problems %q", c.problems)
			}
		})
	}
}

func TestTurns(t *testing.T) {
	st := &State{Groups: map[string]*GroupState{}}
	var queue []*shows.Group
	for _, g := range []struct {
		id, since, read string
		unread          bool
	}{
		{"new 1", "2026-12-24", "", true}, {"changed today", "2026-12-24", "", false}, {"new 2", "2026-12-24", "", true},
		{"changed first", "2026-12-20", "", false}, {"new 3", "2026-12-24", "", true}, {"was new", "2026-12-22", "2026-12-21", true},
	} {
		queue = append(queue, &shows.Group{ID: g.id, Unread: g.unread})
		st.Groups[g.id] = &GroupState{Since: g.since, LastRead: g.read}
	}
	var got []string
	for _, g := range inTurn(queue, st) {
		got = append(got, g.ID)
	}
	if want := []string{"new 1", "new 2", "changed first", "was new", "changed today", "new 3"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBadPages(t *testing.T) {
	full := []string{"Hamlet", "January 8 - 24, 2027", "one", "two", "three", "four", "five", "six"}
	s := newSite(titled("Hamlet"))
	s.state.Shows[0].SoldOut = shows.No
	s.visit(t, full...)

	s.visit(t, "Sorry", "Error", "Try March 5, 2027")
	if s.state.Pages[listing].Bad == "" {
		t.Error("a page that suddenly got short was believed")
	}
	if ch := s.visit(t, "Sorry", "Error", "Try March 5, 2027"); len(ch) == 0 {
		t.Error("a page that stayed short was ignored")
	}

	s.visit(t, full...)
	for day := range 5 {
		s.visit(t)
		if got, want := len(s.problems) > 0, day >= badDays; got != want {
			t.Errorf("day %d without the page: problems %q", day, s.problems)
		}
		want := shows.No
		if day >= unknownAfter {
			want = shows.Unknown
		}
		if got := s.state.Shows[0].SoldOut; got != want {
			t.Errorf("day %d without the page: sold out %s, want %s", day, got, want)
		}
	}
}

func TestSkipOffLimits(t *testing.T) {
	s := newSite(titled("Hamlet"))
	blocked := "https://troupe.ludus.com/{year}/hamlet"
	s.group.Pages = append(s.group.Pages, blocked)
	s.state.Shows[0].SourceURLs = []string{blocked, listing}
	s.state.Shows[0].TicketURL = blocked
	skipOffLimits(s.group, s.state)
	if got := groupURLs(s.group, s.state, "2026-12-24"); !slices.Equal(got, []string{listing}) {
		t.Errorf("reads %v", got)
	}
	if s.state.Shows[0].TicketURL != blocked {
		t.Error("lost the ticket link")
	}
}

func TestReportOnce(t *testing.T) {
	var sent []string
	fail := false
	j := &Job{Log: t.Logf, Mail: func(subject, body string) error {
		if fail {
			return fmt.Errorf("no mail today")
		}
		sent = append(sent, body)
		return nil
	}}
	st := &State{Problems: map[string]string{}}
	a, ab := map[string]string{"a": "A broke"}, map[string]string{"a": "A broke", "b": "B broke"}
	for i, step := range []struct {
		problems map[string]string
		fail     bool
		want     string // the email, if one is due
	}{
		{a, true, ""},
		{a, false, "A broke\n"},
		{a, false, ""},
		{ab, false, "B broke\n\nStill broken from before: 1. The rest is in the log.\n"},
		{nil, false, ""},
		{a, false, "A broke\n"},
	} {
		sent, fail = nil, step.fail
		if err := j.report(st, step.problems, "2026-12-24"); (err != nil) != step.fail {
			t.Errorf("step %d: %v", i, err)
		}
		if got := strings.Join(sent, ""); got != step.want {
			t.Errorf("step %d: sent %q, want %q", i, got, step.want)
		}
	}
}

func TestAnswers(t *testing.T) {
	lines := []string{
		"Macbeth", "March 5 - 20, 2027", "Fridays and Saturdays at 7:30 PM", "A Scottish general is told he will be king.",
		"Tickets $25", "Hamlet", "January 8 - 24, 2027", "SOLD OUT", "Othello is cancelled",
		"November 1–6 | Fall Fest", "JAN", "1 - 2", "FRI - SAT", "BT Kingsley", "7:00PM",
	}
	for _, tt := range []struct {
		name, answer string
		want         string // the group's new or changed show
		rejected     int
	}{
		{"a new show",
			`{"title":"Macbeth","start":"2027-03-05","end":"2027-03-20","performances":["2027-03-05T19:30","2027-03-06T19:30"],"price":"$25","description":"A Scottish general is told he will be king.","types":["play"],"page":1}`,
			"Macbeth 2027-03-05 2027-03-20 [2027-03-05T19:30 2027-03-06T19:30] $25 unknown A Scottish general is told he will be king.", 0},
		{"details that aren't on the page",
			`{"title":"Macbeth","start":"2027-03-05","end":"2027-03-20","performances":["2027-03-05T19:30","2027-03-06T14:00","2027-03-07T19:30"],"price":"$40","description":"A thrilling tale of ambition.","sold_out":"yes","sold_out_quote":"all gone","page":1}`,
			"Macbeth 2027-03-05 2027-03-20 [2027-03-05T19:30]  unknown ", 0},
		{"a date without a year that could be last month",
			`{"title":"Fall Fest","start":"2027-11-01","end":"2027-11-06","page":1}`, "Fall Fest 2027-11-01 2027-11-06 []  unknown ", 0},
		{"a month and day on separate lines",
			`{"title":"BT Kingsley","start":"2027-01-01","end":"2027-01-02","performances":["2027-01-01T19:00","2027-01-02T19:00"],"page":1}`,
			"BT Kingsley 2027-01-01 2027-01-02 [2027-01-01T19:00 2027-01-02T19:00]  unknown ", 0},
		{"a made-up title", `{"title":"King Lear","start":"2027-03-05","page":1}`, "", 1},
		{"a made-up date", `{"title":"Macbeth","start":"2027-04-05","page":1}`, "", 1},
		{"a show we have, sold out", `{"known_id":"troupe--hamlet","title":"Hamlet","sold_out":"yes","sold_out_quote":"SOLD OUT","page":1}`,
			"Hamlet 2027-01-08 2027-01-24 []  yes ", 0},
		{"a cancelled show", `{"known_id":"troupe--othello","title":"Othello","cancelled":true,"page":1}`, "Othello cancelled", 0},
		{"nothing", ``, "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := parse(t, lines...)
			c := newClock(noon)
			gs := &GroupState{Shows: titled("Hamlet", "Othello")}
			q := newQuestion(&shows.Group{ID: "troupe"}, gs.Shows, []change{{URL: listing, Lines: pageLines(d, true, noon)}}, []*page.Doc{d}, c)
			before := map[string]bool{}
			text := func(s *shows.Show) string {
				if s.Cancelled {
					return s.Title + " cancelled"
				}
				return fmt.Sprintf("%s %s %s %v %s %s %s", s.Title, s.Start, s.End, s.Performances, s.Price, s.SoldOut, s.Description)
			}
			for _, s := range gs.Shows {
				before[text(s)] = true
			}
			_, rejected, err := q.apply(`{"shows":[`+tt.answer+`]}`, "model", gs, c)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range gs.Shows {
				if !before[text(s)] {
					got = append(got, text(s))
				}
			}
			if strings.Join(got, "\n") != tt.want || len(rejected) != tt.rejected {
				t.Errorf("got %q, want %q; rejected %q", got, tt.want, rejected)
			}
		})
	}
}

// TestRead asks a stand-in for Gemini about a change, and checks when we stop asking.
func TestRead(t *testing.T) {
	reply := `{"shows":[]}`
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": reply}}}}}})
	}))
	defer api.Close()
	j := &Job{
		Log: t.Logf, Fetch: func(string) (*fetch.Page, error) { return nil, fetch.ErrNotSaved },
		AI: &gemini.Client{Limit: 10, Store: store.Folder(t.TempDir()), Now: func() time.Time { return noon }, Log: t.Logf, URL: api.URL},
	}
	base := []string{"Hamlet", "January 8 - 24, 2027", "Join us"}
	news := append(slices.Clone(base), "Macbeth", "March 5 - 20, 2027")
	s := newSite(titled("Hamlet"))
	s.visit(t, base...)
	ask := func() error {
		t.Helper()
		ch := s.visit(t, news...)
		if len(ch) == 0 {
			t.Fatal("the change was forgotten before it was read")
		}
		return j.read(s.group, s.state, ch, map[string]fetched{listing: {Doc: parse(t, news...)}}, newClock(noon), s.problems, map[string]int{})
	}

	reply = `{"shows":[{"title":"King Lear","page":1}]}`
	for try := 1; try < aiTries; try++ {
		if err := ask(); err == nil || len(s.problems) > 0 {
			t.Errorf("try %d: %v, problems %q", try, err, s.problems)
		}
	}
	if err := ask(); err != nil || s.problems["ai troupe"] == "" {
		t.Errorf("last try: %v, problems %q", err, s.problems)
	}
	if ch := s.visit(t, news...); len(ch) > 0 {
		t.Error("still asking after giving up")
	}

	news = append(news, "Othello", "May 7 - 9, 2027")
	reply = `{"shows":[{"title":"Othello","start":"2027-05-07","end":"2027-05-09","page":1}]}`
	if err := ask(); err != nil || len(s.problems) > 0 {
		t.Errorf("%v, problems %q", err, slices.Collect(maps.Values(s.problems)))
	}
	if got, want := s.shown(), []string{"Hamlet", "Othello"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

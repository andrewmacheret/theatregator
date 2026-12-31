package job

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/andrewmacheret/theatregator/internal/dates"
	"github.com/andrewmacheret/theatregator/internal/fetch"
	"github.com/andrewmacheret/theatregator/internal/page"
	"github.com/andrewmacheret/theatregator/internal/reader"
	"github.com/andrewmacheret/theatregator/internal/shows"
)

// How much of each page the AI sees
const (
	wholePage = 350 // lines; longer pages are cut to what's near the new lines
	near      = 25
	perPage   = 25000 // characters
	perAsk    = 90000
	askLinks  = 100
	askImages = 40
)

var (
	kinds   = shows.AboutTypes(shows.Kinds)
	who, by = func() (who, by []shows.Type) {
		for _, t := range shows.Who {
			if slices.Contains(shows.PerformedBy, t.ID) {
				by = append(by, t)
			} else {
				who = append(who, t)
			}
		}
		return who, by
	}()
	system = `You keep a list of upcoming theatre in the Seattle area. You get a theatre group's web pages that changed, and the shows we already have for it. Report only the shows that are new or whose details changed.

Lines starting with + are new on the page. The rest is there for context.

Include: plays, musicals, opera, dance, stand-up, sketch, improv, cabaret, burlesque, drag, circus, puppetry, magic, staged readings and variety shows, performed for an audience in person, that have not ended.
Leave out: concerts, albums and DJ nights; films; lectures, podcasts and author talks; open mics; classes, camps, auditions and workshops; parties, fundraisers and galas; tours of the building; rentals that aren't performances; anything outside the area from Tacoma to Everett, Vashon and Bainbridge.

Rules:
- Copy facts from the pages. Never guess. Leave a field null when the pages don't say.
- A production is one show, however many performances it has. A regular weekly show is one show, with "recurring" saying when, like "Fridays and Saturdays 7:30 PM".
- known_id: the id of the show we already have, when it's the same production. Then fill in only the fields the pages now say something different about.
- title: exactly as the page writes it, in normal capitals, without the company's name, dates or "sold out".
- Dates are YYYY-MM-DD and performances are YYYY-MM-DDTHH:MM, in Seattle time. List every performance the pages give. performances_complete is true only if the pages list every performance.
- When the pages leave out the year, pick the one where the weekday matches, or the next time that date comes.
- description: one or two sentences copied from the page that say what the show is about, up to 200 characters. No hype about tickets.
- price: short, like "$25-$45", "Pay what you can" or "Free".
- venue: the place's name, then its street address if given.
- sold_out: "yes" if every remaining performance is sold out, "some" if only some are, otherwise null. sold_out_quote: the exact words on the page that say so.
- cancelled: true only if the page says a known show is cancelled.
- page, show_page, ticket_page and picture are numbers from the lists you're given. page is the page the facts came from. show_page is the show's own page. ticket_page is where to buy tickets. picture is the show's poster or photo, never a logo.
- types: what kind of show it is, from this list. Pick every one that fits, usually one or two, and always at least one:
` + kinds + `
- types can also have, when the pages say so:
` + shows.AboutTypes(who) + `
- performed_by: "professional", or one of these:
` + shows.AboutTypes(by) + `
- An empty list is the right answer when nothing about a show changed.`
)

func strOrNull(desc ...string) map[string]any {
	m := map[string]any{"type": []string{"string", "null"}}
	if len(desc) > 0 {
		m["description"] = desc[0]
	}
	return m
}

var (
	intOrNull = map[string]any{"type": []string{"integer", "null"}}
	schema    = map[string]any{
		"type": "object", "required": []string{"shows"},
		"properties": map[string]any{"shows": map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "required": []string{"title", "page"},
			"properties": map[string]any{
				"known_id": strOrNull(), "title": map[string]any{"type": "string"}, "cancelled": map[string]any{"type": "boolean"},
				"start": strOrNull("first day"), "end": strOrNull("last day"),
				"performances":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"performances_complete": map[string]any{"type": "boolean"},
				"recurring":             strOrNull(), "venue": strOrNull(), "city": strOrNull(), "price": strOrNull(), "description": strOrNull(),
				"producer":     strOrNull("the company putting it on, if it isn't this group"),
				"types":        map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": shows.Types}},
				"performed_by": strOrNull("professional, community, college or youth"),
				"sold_out":     strOrNull(), "sold_out_quote": strOrNull(),
				"page": map[string]any{"type": "integer"}, "show_page": intOrNull, "ticket_page": intOrNull, "picture": intOrNull,
			},
		}}},
	}
)

type answer struct {
	KnownID              string   `json:"known_id"`
	Title                string   `json:"title"`
	Cancelled            bool     `json:"cancelled"`
	Producer             string   `json:"producer"`
	Start                string   `json:"start"`
	End                  string   `json:"end"`
	Performances         []string `json:"performances"`
	PerformancesComplete bool     `json:"performances_complete"`
	Recurring            string   `json:"recurring"`
	Venue                string   `json:"venue"`
	City                 string   `json:"city"`
	Price                string   `json:"price"`
	Description          string   `json:"description"`
	Types                []string `json:"types"`
	PerformedBy          string   `json:"performed_by"`
	SoldOut              string   `json:"sold_out"`
	SoldOutQuote         string   `json:"sold_out_quote"`
	Page                 int      `json:"page"`
	ShowPage             int      `json:"show_page"`
	TicketPage           int      `json:"ticket_page"`
	Picture              int      `json:"picture"`
}

// question is one group's changed pages, as sent to the AI.
type question struct {
	group *shows.Group
	known []*shows.Show
	pages []change // numbered from 1
	docs  []*page.Doc
	links []string // numbered after the pages
	pics  []string
	text  string
}

// newQuestion writes the prompt. docs holds the page of each change.
func newQuestion(g *shows.Group, known []*shows.Show, changes []change, docs []*page.Doc, c clock) *question {
	q := &question{group: g, known: known, pages: changes, docs: docs}
	var b strings.Builder
	fmt.Fprintf(&b, "Today is %s.\nGroup: %s (%s), %s\n", c.Time.Format("Monday, January 2, 2006"), g.Name, g.Kind, g.City)
	if g.Note != "" {
		fmt.Fprintf(&b, "About it: %s\n", g.Note)
	}
	b.WriteString("\nShows we have:\n")
	n := 0
	for _, s := range known {
		if s.Over(c.Today) {
			continue
		}
		n++
		j, _ := json.Marshal(map[string]any{"id": s.ID, "title": s.Title, "start": s.Start, "end": s.End, "performances": s.Performances, "recurring": s.Recurring, "venue": s.Venue, "price": s.Price, "sold_out": s.SoldOut})
		b.Write(j)
		b.WriteByte('\n')
	}
	if n == 0 {
		b.WriteString("none\n")
	}
	var links, pics strings.Builder
	seen := map[string]bool{}
	for i, ch := range changes {
		if b.Len() > perAsk {
			break
		}
		fmt.Fprintf(&b, "\n--- Page %d: %s\n%s", i+1, docs[i].URL, excerpt(ch))
	}
	for i, d := range docs {
		seen[d.URL] = true
		n := 0
		for _, l := range d.Links {
			if n >= askLinks {
				break
			}
			if seen[l.URL] || dullPath.MatchString(l.URL) || fetchable(l.URL) == "" {
				continue
			}
			seen[l.URL] = true
			n++
			q.links = append(q.links, l.URL)
			fmt.Fprintf(&links, "%d: %s | %s\n", len(changes)+len(q.links), l.Text, l.URL)
		}
		n = 0
		for _, l := range d.Images {
			if n >= askImages {
				break
			}
			if seen[l.URL] || strings.Contains(strings.ToLower(l.URL+l.Text), "logo") || strings.HasSuffix(l.URL, ".svg") {
				continue
			}
			seen[l.URL] = true
			n++
			q.pics = append(q.pics, l.URL)
			fmt.Fprintf(&pics, "%d (page %d): %s | %s\n", len(q.pics), i+1, l.Text, l.URL)
		}
	}
	fmt.Fprintf(&b, "\n--- Links, for show_page and ticket_page (a page's own number works too)\n%s\n--- Pictures\n%s", links.String(), pics.String())
	q.text = b.String()
	return q
}

func fetchable(u string) string {
	if p, err := url.Parse(u); err != nil || p.Scheme != "http" && p.Scheme != "https" {
		return ""
	}
	return u
}

// excerpt is a page with its new lines marked, cut to the parts near them when it's long.
func excerpt(c change) string {
	var b strings.Builder
	keep := func(i int) bool {
		if len(c.Lines) <= wholePage {
			return true
		}
		for j := max(0, i-near); j <= min(len(c.Lines)-1, i+near); j++ {
			if c.New[j] && c.Lines[j].News {
				return true
			}
		}
		return false
	}
	gap := false
	for i, l := range c.Lines {
		if strings.HasPrefix(l.Text, "Link: ") {
			continue // links have their own list
		}
		if !keep(i) {
			gap = true
			continue
		}
		if b.Len() > perPage {
			b.WriteString("...\n")
			break
		}
		if gap {
			b.WriteString("...\n")
			gap = false
		}
		if c.New[i] {
			b.WriteString("+ ")
		}
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// facts is everything on the pages that an answer has to agree with.
type facts struct {
	slug   string
	text   string
	days   map[string]bool
	clocks map[string]bool
	names  map[time.Weekday]bool
}

var (
	weekday  = regexp.MustCompile(`(?i)\b(sun|mon|tue|wed|thu|fri|sat)(?:s|day|sday|nesday|rsday|urday|urs?)?s?\b`)
	number   = regexp.MustCompile(`\d+(?:\.\d\d)?`)
	month    = regexp.MustCompile(`(?i)^(?:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\.?$`)
	soldWord = regexp.MustCompile(`(?i)sold[\s-]?out|not available|wait ?list|no tickets`)
	plain    = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "–", "-", "—", "-", "\u00a0", " ")
)

var shortDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func simple(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(plain.Replace(s))), " ")
}

func (q *question) facts(today time.Time) *facts {
	f := &facts{days: map[string]bool{}, clocks: map[string]bool{}, names: map[time.Weekday]bool{}}
	var b strings.Builder
	for i, c := range q.pages {
		b.WriteString(q.docs[i].Title + " ")
		for j, l := range c.Lines {
			b.WriteString(l.Text)
			b.WriteByte(' ')
			text := l.Text
			if month.MatchString(text) && j+1 < len(c.Lines) {
				text += " " + c.Lines[j+1].Text // the day is often on its own line
			}
			for _, m := range dates.Find(text) {
				for _, t := range m.Possible(today) {
					f.days[t.Format(time.DateOnly)] = true
					if m.Hour >= 0 {
						f.clocks[t.Format("15:04")] = true
					}
				}
			}
			for t := range dates.Clocks(l.Text) {
				f.clocks[t] = true
			}
			for _, m := range weekday.FindAllStringSubmatch(l.Text, -1) {
				f.names[time.Weekday(slices.Index(shortDays, strings.ToLower(m[1])))] = true
			}
		}
		for _, e := range q.docs[i].Events {
			for _, s := range []string{e.Start, e.End} {
				if len(s) >= 10 {
					f.days[s[:10]] = true
				}
				if t, ok := reader.EventTime(s); ok {
					f.days[t[:10]], f.clocks[t[11:]] = true, true
				}
			}
		}
	}
	f.text = simple(b.String())
	f.slug = "-" + shows.Slug(b.String()) + "-"
	return f
}

// check drops the details of an answer that aren't on the pages, and returns why the whole answer is no good, if so.
func (f *facts) check(a *answer) (dropped []string, bad string) {
	drop := func(why string, clear func()) {
		dropped = append(dropped, why)
		clear()
	}
	if t := shows.Slug(a.Title); t == "" || !strings.Contains(f.slug, "-"+t+"-") {
		return nil, fmt.Sprintf("the title %q isn't on the pages", a.Title)
	}
	for _, d := range []*string{&a.Start, &a.End} {
		if *d == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, *d); err != nil || !f.days[*d] {
			return nil, fmt.Sprintf("%q: the date %s isn't on the pages", a.Title, *d)
		}
	}
	if a.End != "" && a.End < a.Start {
		return nil, fmt.Sprintf("%q ends %s, before it starts %s", a.Title, a.End, a.Start)
	}
	slices.Sort(a.Performances)
	a.Performances = slices.Compact(a.Performances)
	all := len(a.Performances)
	a.Performances = slices.DeleteFunc(a.Performances, func(p string) bool {
		t, err := time.Parse("2006-01-02T15:04", p)
		if err != nil || !f.clocks[p[11:]] {
			return true
		}
		inRun := a.Start != "" && a.End != "" && p[:10] >= a.Start && p[:10] <= a.End && f.names[t.Weekday()]
		return !f.days[p[:10]] && !inRun
	})
	if n := all - len(a.Performances); n > 0 {
		dropped = append(dropped, fmt.Sprintf("%d performance times", n))
		a.PerformancesComplete = false
	}
	if n := len(a.Performances); n > 0 {
		if a.Start == "" || a.Performances[0][:10] < a.Start {
			a.Start = a.Performances[0][:10]
		}
		a.End = max(a.End, a.Performances[n-1][:10])
	} else {
		a.PerformancesComplete = false
	}
	for _, n := range number.FindAllString(a.Price, -1) {
		if !strings.Contains(f.text, strings.TrimSuffix(n, ".00")) {
			drop("price "+a.Price, func() { a.Price = "" })
			break
		}
	}
	if a.SoldOut != shows.Yes && a.SoldOut != shows.Some {
		a.SoldOut = ""
	} else if quote := simple(a.SoldOutQuote); !soldWord.MatchString(quote) || !strings.Contains(f.text, quote) {
		drop("sold out "+a.SoldOut, func() { a.SoldOut = "" })
	}
	if a.Description != "" && !strings.Contains(f.slug, firstWords(a.Description, 5)) {
		drop("description", func() { a.Description = "" })
	}
	if a.Venue != "" && !strings.Contains(f.slug, firstWords(strings.Split(a.Venue, ",")[0], 3)) {
		drop("venue "+a.Venue, func() { a.Venue = "" })
	}
	a.Types = slices.DeleteFunc(a.Types, func(t string) bool { return !slices.Contains(shows.Types, t) })
	if !slices.Contains(shows.PerformedBy, a.PerformedBy) {
		a.PerformedBy = ""
	}
	return dropped, ""
}

func firstWords(s string, n int) string {
	w := strings.Split(shows.Slug(s), "-")
	return "-" + strings.Join(w[:min(n, len(w))], "-") + "-"
}

// address turns a number from the prompt's list into a link.
func (q *question) address(n int) string {
	switch {
	case n >= 1 && n <= len(q.docs):
		return q.docs[n-1].URL
	case n > len(q.docs) && n <= len(q.docs)+len(q.links):
		return q.links[n-len(q.docs)-1]
	}
	return ""
}

// apply checks the AI's answer against the pages and updates the group's shows. It returns what it
// changed and which shows it turned down.
func (q *question) apply(raw, model string, gs *GroupState, c clock) (did, rejected []string, err error) {
	var out struct{ Shows []answer }
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, nil, err
	}
	f := q.facts(c.Time)
	for _, a := range out.Shows {
		a.Title = strings.TrimSpace(a.Title)
		dropped, bad := f.check(&a)
		s := q.find(&a, gs)
		if a.Cancelled && s != nil {
			if strings.Contains(f.text, "cancel") {
				s.Cancelled = true
				did = append(did, "cancelled "+s.ID)
			} else {
				rejected = append(rejected, fmt.Sprintf("%q: the pages don't say it's cancelled", a.Title))
			}
			continue
		}
		if bad != "" {
			rejected = append(rejected, bad)
			continue
		}
		note := ""
		if len(dropped) > 0 {
			note = " (not on the pages: " + strings.Join(dropped, "; ") + ")"
		}
		if s != nil {
			q.update(s, &a, model)
			did = append(did, "updated "+s.ID+note)
			continue
		}
		s = &shows.Show{Title: a.Title, SoldOut: shows.Unknown}
		s.SetTypes(a.Types)
		q.update(s, &a, model)
		if s.Over(c.Today) {
			continue
		}
		s.Description, s.PerformedBy, s.Producer = cut(a.Description, 200), a.PerformedBy, a.Producer
		s.ID = shows.NewID(q.group.ID, s, gs.Shows)
		s.TitleSeen = true
		gs.Shows = append(gs.Shows, s)
		did = append(did, "added "+s.ID+note)
	}
	return did, rejected, nil
}

// find returns the show an answer is about, if we have it.
func (q *question) find(a *answer, gs *GroupState) *shows.Show {
	for _, s := range gs.Shows {
		if a.KnownID != "" && s.ID == a.KnownID {
			return s
		}
	}
	for _, s := range gs.Shows {
		if shows.Slug(s.Title) == shows.Slug(a.Title) && (a.Start == "" || s.Start == "" || a.Start <= cmp.Or(s.Last(), a.Start) && s.Start <= max(a.End, a.Start)) {
			return s
		}
	}
	return nil
}

func (q *question) update(s *shows.Show, a *answer, model string) {
	set := func(to *string, v string) {
		if v != "" {
			*to = v
		}
	}
	if slices.Contains(s.Types, shows.Other) && len(a.Types) > 0 {
		s.SetTypes(a.Types) // the pages say now
	}
	set(&s.Start, a.Start)
	set(&s.End, a.End)
	if a.PerformancesComplete {
		s.Performances, s.PerformancesComplete = a.Performances, true
	} else if len(a.Performances) > 0 || a.Start != "" || a.End != "" {
		all := append(slices.Clone(s.Performances), a.Performances...)
		slices.Sort(all)
		// The run may have moved, so drop times outside it.
		s.Performances = slices.DeleteFunc(slices.Compact(all), func(p string) bool {
			return p[:10] < s.Start || s.End != "" && p[:10] > s.End
		})
		s.PerformancesComplete = false
	}
	set(&s.Recurring, a.Recurring)
	set(&s.Venue, a.Venue)
	set(&s.City, a.City)
	set(&s.Price, cut(a.Price, 150))
	if s.Description == "" {
		s.Description = cut(a.Description, 200)
	}
	if n := a.Picture; n >= 1 && n <= len(q.pics) {
		s.Image = q.pics[n-1]
	}
	set(&s.ShowURL, q.address(a.ShowPage))
	set(&s.TicketURL, q.address(a.TicketPage))
	if s.ShowURL == "" {
		s.ShowURL = q.address(a.Page)
	}
	if a.SoldOut != "" {
		s.SoldOut, s.SoldOutEvidence, s.SoldOutPerformances = a.SoldOut, a.SoldOutQuote, nil
	}
	for _, u := range []string{q.watched(a.Page), s.ShowURL, s.TicketURL} {
		u, _, _ = strings.Cut(u, "#")
		p, err := url.Parse(u)
		if u != "" && err == nil && !fetch.OffLimits(p.Hostname()) && !slices.Contains(s.SourceURLs, u) && len(s.SourceURLs) < 6 {
			s.SourceURLs = append(s.SourceURLs, u)
		}
	}
	s.ReadBy = model
}

// watched is the address we know a page by, which can differ from the one it redirects to.
func (q *question) watched(n int) string {
	if n >= 1 && n <= len(q.pages) {
		return q.pages[n-1].URL
	}
	return ""
}

func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	s = strings.ToValidUTF8(s[:n], "")
	if i := strings.LastIndexByte(s, ' '); i > n/2 {
		s = s[:i]
	}
	return strings.TrimRight(s, " ,.;:-") + "…"
}

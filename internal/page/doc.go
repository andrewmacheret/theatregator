package page

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

// Doc is what the readers and the change check see of a page.
type Doc struct {
	URL    string   `json:"url"`
	Title  string   `json:"title,omitempty"`
	Lines  []string `json:"lines"`
	Links  []Link   `json:"links,omitempty"`
	Images []Link   `json:"images,omitempty"`
	Events []Event  `json:"events,omitempty"`
	Feed   bool     `json:"feed,omitempty"` // it's an event feed, so Events has every performance
}

type Link struct {
	Text string `json:"text,omitempty"`
	URL  string `json:"url"`
}

// Event is a schema.org event from the page's JSON-LD.
type Event struct {
	Name         string   `json:"name"`
	Start        string   `json:"start"`
	End          string   `json:"end,omitempty"`
	Venue        string   `json:"venue,omitempty"`
	URL          string   `json:"url,omitempty"`
	Image        string   `json:"image,omitempty"`
	Prices       []string `json:"prices,omitempty"`
	Availability []string `json:"availability,omitempty"`
	About        string   `json:"about,omitempty"`
}

var (
	blocks = map[string]bool{
		"address": true, "article": true, "aside": true, "blockquote": true, "br": true, "button": true, "dd": true, "div": true, "dt": true,
		"figcaption": true, "figure": true, "footer": true, "form": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
		"header": true, "hr": true, "li": true, "main": true, "nav": true, "option": true, "p": true, "section": true, "table": true, "td": true,
		"th": true, "title": true, "tr": true, "ul": true,
	}
	skipped   = map[string]bool{"script": true, "style": true, "noscript": true, "svg": true, "iframe": true}
	tracking  = regexp.MustCompile(`^(utm_.*|fbclid|gclid|hxchl|aff|mc_cid|mc_eid|_ga|_gl)$`)
	imageFile = regexp.MustCompile(`(?i)^https?://.*\.(jpe?g|png|webp|gif)(\?|$)`)
	srcsetEnd = regexp.MustCompile(`\s+\d+(?:\.\d+)?[wx]\s*(?:,\s*|$)`)
)

const (
	maxLines  = 3000
	maxLinks  = 400
	maxImages = 150
)

func squash(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(strings.ToValidUTF8(s, ""), " "))
}

// Parse reads an HTML, JSON or plain-text response.
func Parse(final, contentType string, body []byte) (*Doc, error) {
	d := &Doc{URL: final}
	trimmed := bytes.TrimSpace(body)
	if strings.Contains(contentType, "json") || bytes.HasPrefix(trimmed, []byte("{")) || bytes.HasPrefix(trimmed, []byte("[{")) {
		var v any
		if err := json.Unmarshal(trimmed, &v); err != nil {
			return nil, err
		}
		if !d.readFeed(v) && !d.readPosts(v) {
			d.flatten("", v)
		}
		return d, nil
	}
	if !strings.Contains(contentType, "html") && !bytes.HasPrefix(trimmed, []byte("<")) {
		if !strings.HasPrefix(contentType, "text/") {
			return nil, fmt.Errorf("can't read %s", contentType)
		}
		for l := range strings.Lines(string(trimmed)) {
			d.add(l)
		}
		return d, nil
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	d.Title = squash(doc.Find("title").First().Text())
	d.readLines(doc)
	d.readLinks(doc)
	d.readEvents(doc)
	return d, nil
}

// readFeed reads the feed of the WordPress plugin The Events Calendar.
func (d *Doc) readFeed(v any) bool {
	m, _ := v.(map[string]any)
	list, _ := m["events"].([]any)
	for _, x := range list {
		e, _ := x.(map[string]any)
		if str(e["title"]) == "" || str(e["start_date"]) == "" {
			return false
		}
		ev := Event{Name: str(e["title"]), Start: str(e["start_date"]), End: str(e["end_date"]), URL: str(e["url"]), Image: str(e["image"])}
		if l, ok := e["venue"].(map[string]any); ok {
			ev.Venue = str(l["venue"])
		}
		if c := str(e["cost"]); c != "" {
			ev.Prices = []string{c}
		}
		d.Events = append(d.Events, ev)
		if ev.Image != "" {
			d.Images = append(d.Images, Link{ev.Name, ev.Image})
		}
		if h, err := goquery.NewDocumentFromReader(strings.NewReader(str(e["description"]))); err == nil {
			d.add(ev.Name + ": " + Visible(h))
		}
	}
	d.Feed = len(list) > 0
	return d.Feed
}

// readPosts reads a list of posts from WordPress's own API, one line for each.
func (d *Doc) readPosts(v any) bool {
	list, _ := v.([]any)
	for _, x := range list {
		p, _ := x.(map[string]any)
		text := func(k string) string {
			m, _ := p[k].(map[string]any)
			return plainText(str(m["rendered"]))
		}
		title, link := text("title"), str(p["link"])
		if title == "" || link == "" {
			return false
		}
		d.add(title + " | " + text("excerpt"))
		d.Links = append(d.Links, Link{title, link})
	}
	return len(list) > 0
}

// plainText drops the tags from a bit of HTML.
func plainText(s string) string {
	if !strings.ContainsAny(s, "<&") {
		return s
	}
	h, err := goquery.NewDocumentFromReader(strings.NewReader(s))
	if err != nil {
		return s
	}
	return Visible(h)
}

func (d *Doc) add(s string) {
	if s = squash(s); s != "" && len(d.Lines) < maxLines {
		d.Lines = append(d.Lines, s)
	}
}

// flatten turns a JSON response into "key: value" lines, sorted so they compare.
func (d *Doc) flatten(key string, v any) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			d.flatten(k, x[k])
		}
	case []any:
		for _, e := range x {
			d.flatten(key, e)
		}
	case string:
		if imageFile.MatchString(x) {
			d.Images = append(d.Images, Link{URL: x})
			return
		}
		if strings.Contains(x, "<") {
			if h, err := goquery.NewDocumentFromReader(strings.NewReader(x)); err == nil {
				x = Visible(h)
			}
		}
		if squash(x) != "" {
			d.add(key + ": " + x)
		}
	case float64:
		d.add(fmt.Sprintf("%s: %v", key, x))
	}
}

func (d *Doc) readLines(doc *goquery.Document) {
	var b strings.Builder
	flush := func() { d.add(b.String()); b.Reset() }
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		// Triple Door's pages are Turbo streams, which hold everything in templates.
		if n.Type == html.ElementNode && (skipped[n.Data] || n.Data == "template" && n.Parent.Data != "turbo-stream") {
			return
		}
		block := n.Type == html.ElementNode && blocks[n.Data]
		if block {
			flush()
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			flush()
		} else if n.Type == html.ElementNode {
			b.WriteByte(' ')
		}
	}
	doc.Find("body").Each(func(_ int, s *goquery.Selection) { walk(s.Nodes[0]) })
	flush()
	if m := Meta(doc, "og:description", "description"); m != "" {
		d.add("Page description: " + m)
	}
}

// Clean resolves a link and drops tracking parameters, so the same page always has the same address.
func Clean(base *url.URL, raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	// Some ticket sites are apps that choose the show with what follows the #.
	if len(u.Fragment) < 2 || u.Fragment[0] != '/' {
		u.Fragment = ""
	}
	if u.RawQuery != "" {
		var keep []string
		for part := range strings.SplitSeq(u.RawQuery, "&") {
			if name, _, _ := strings.Cut(part, "="); !tracking.MatchString(name) {
				keep = append(keep, part)
			}
		}
		u.RawQuery = strings.Join(keep, "&")
	}
	return u.String()
}

func label(sel string, s *goquery.Selection) string {
	text, _ := s.Attr("alt")
	if sel == "a[href]" {
		text = squash(s.Text())
		if text == "" {
			text, _ = s.Find("img[alt]").First().Attr("alt")
		}
		if text == "" {
			text, _ = s.Attr("aria-label")
		}
	}
	if text = squash(text); len(text) > 90 {
		text = strings.ToValidUTF8(text[:90], "")
	}
	return text
}

func (d *Doc) readLinks(doc *goquery.Document) {
	base, _ := url.Parse(d.URL)
	if h, ok := doc.Find("base[href]").First().Attr("href"); ok && base != nil {
		if b, err := base.Parse(h); err == nil {
			base = b
		}
	}
	collect := func(sel string, attrs []string, limit int) []Link {
		var out []Link
		seen := map[string]int{}
		doc.Find(sel).Each(func(_ int, s *goquery.Selection) {
			text := label(sel, s)
			for _, a := range attrs {
				v, ok := s.Attr(a)
				if !ok {
					continue
				}
				if strings.Contains(a, "srcset") {
					v = largest(v)
				}
				u := Clean(base, v)
				if u == "" || u == d.URL {
					continue
				}
				if i, ok := seen[u]; ok {
					if out[i].Text == "" {
						out[i].Text = text
					}
				} else if len(out) < limit {
					seen[u] = len(out)
					out = append(out, Link{text, u})
				}
				return
			}
		})
		return out
	}
	d.Links = collect("a[href]", []string{"href"}, maxLinks)
	if og := Clean(base, Meta(doc, "og:image", "twitter:image")); og != "" {
		d.Images = append(d.Images, Link{"main picture for this page", og})
	}
	for _, i := range collect("img, source", []string{"data-src", "data-lazy-src", "data-image", "data-srcset", "srcset", "src"}, maxImages) {
		if !slices.ContainsFunc(d.Images, func(l Link) bool { return l.URL == i.URL }) {
			d.Images = append(d.Images, i)
		}
	}
}

// largest picks the last candidate of a srcset, which is the biggest on the sites we read.
func largest(srcset string) string {
	for _, p := range slices.Backward(srcsetEnd.Split(strings.TrimSpace(srcset), -1)) {
		if p = strings.TrimSpace(p); p != "" {
			return p
		}
	}
	return ""
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return squash(html.UnescapeString(x))
	case []any:
		if len(x) > 0 {
			return str(x[0])
		}
	case map[string]any:
		for _, k := range []string{"url", "contentUrl", "name"} {
			if s := str(x[k]); s != "" {
				return s
			}
		}
	case float64:
		return fmt.Sprint(x)
	}
	return ""
}

func readEvent(x map[string]any) Event {
	e := Event{Name: str(x["name"]), Start: str(x["startDate"]), End: str(x["endDate"]), URL: str(x["url"]), Image: str(x["image"])}
	if l, ok := x["location"].(map[string]any); ok {
		e.Venue = str(l["name"])
	}
	e.About = plainText(str(x["description"]))
	offers, ok := x["offers"].([]any)
	if !ok && x["offers"] != nil {
		offers = []any{x["offers"]}
	}
	for _, o := range offers {
		m, ok := o.(map[string]any)
		if !ok {
			continue
		}
		for _, k := range []string{"price", "lowPrice", "highPrice"} {
			if p := str(m[k]); p != "" && !slices.Contains(e.Prices, p) {
				e.Prices = append(e.Prices, p)
			}
		}
		a := str(m["availability"])
		if a = a[strings.LastIndex(a, "/")+1:]; a != "" && !slices.Contains(e.Availability, a) {
			e.Availability = append(e.Availability, a)
		}
	}
	return e
}

func (d *Doc) readEvents(doc *goquery.Document) {
	seen := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			t := fmt.Sprint(x["@type"])
			if strings.Contains(t, "Event") && !strings.Contains(t, "Venue") && str(x["startDate"]) != "" {
				if e := readEvent(x); !seen[e.Name+e.Start] {
					seen[e.Name+e.Start] = true
					d.Events = append(d.Events, e)
				}
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	doc.Find(`script[type="application/ld+json"]`).Each(func(_ int, s *goquery.Selection) {
		var v any
		if json.Unmarshal([]byte(s.Text()), &v) == nil {
			walk(v)
		}
	})
	slices.SortFunc(d.Events, func(a, b Event) int { return strings.Compare(a.Start+a.Name, b.Start+b.Name) })
}

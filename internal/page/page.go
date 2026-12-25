// Package page pulls text and metadata out of HTML documents.
package page

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
)

var spaceRe = regexp.MustCompile(`\s+`)

// Visible returns the page text without scripts or styles.
func Visible(doc *goquery.Document) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript" || n.Data == "svg") {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range doc.Nodes {
		walk(n)
	}
	return strings.TrimSpace(spaceRe.ReplaceAllString(b.String(), " "))
}

// Meta returns the first non-empty <meta> value among the given names.
func Meta(doc *goquery.Document, names ...string) string {
	for _, n := range names {
		v, _ := doc.Find(`meta[property="` + n + `"], meta[name="` + n + `"]`).First().Attr("content")
		if v = strings.TrimSpace(spaceRe.ReplaceAllString(v, " ")); v != "" {
			return v
		}
	}
	return ""
}

// CountEvents counts schema.org objects whose type ends in "Event" or "Festival".
func CountEvents(v any) int {
	n := 0
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			n += CountEvents(e)
		}
	case map[string]any:
		t := fmt.Sprint(x["@type"])
		if strings.Contains(t, "Event") && !strings.Contains(t, "EventVenue") && x["startDate"] != nil {
			n++
		}
		for _, e := range x {
			n += CountEvents(e)
		}
	}
	return n
}

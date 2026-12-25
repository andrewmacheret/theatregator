package page

import (
	"slices"
	"testing"
)

func TestWordPressPosts(t *testing.T) {
	d, err := Parse("https://a.org/wp-json/wp/v2/shows", "application/json", []byte(`[
		{"title":{"rendered":"Tom &#038; Jerry"},"link":"https://a.org/tom","excerpt":{"rendered":"<p>Jan 9 at the <b>Paramount</b></p>"}},
		{"title":{"rendered":"Hamlet"},"link":"https://a.org/hamlet","excerpt":{"rendered":""}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Tom & Jerry | Jan 9 at the Paramount", "Hamlet |"}; !slices.Equal(d.Lines, want) || len(d.Links) != 2 || d.Links[1].URL != "https://a.org/hamlet" {
		t.Errorf("read %q %v", d.Lines, d.Links)
	}
}

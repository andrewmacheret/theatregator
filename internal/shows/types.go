package shows

import (
	"fmt"
	"slices"
	"strings"
)

// Type is a tag people can filter by. The AI and the page both use its description.
type Type struct {
	ID    string `json:"id"`
	About string `json:"about"`
	Who   bool   `json:"who,omitempty"` // who it's for or by, not what kind of show it is
}

const Other = "other"

// Kinds are what a show is. A show can be several.
var Kinds = []Type{
	{ID: "play", About: "A story acted out on stage, mostly in speech."},
	{ID: "musical", About: "A story told in songs as well as speech."},
	{ID: "opera", About: "A story that is sung nearly all the way through, by trained voices with live music."},
	{ID: "dance", About: "Ballet, modern, hip-hop or any other show that is mainly dance."},
	{ID: "comedy", About: "Stand-up, sketch and other shows made mainly to get laughs. A funny play is just a play."},
	{ID: "improv", About: "Made up on the spot, often from what the audience suggests."},
	{ID: "cabaret", About: "Songs, comedy or drag as a set of acts, in a nightclub setting. Not always for adults, unlike burlesque."},
	{ID: "burlesque", About: "Striptease as theatre, with costumes, dance and humor. For adults. Many cabarets include some."},
	{ID: "circus", About: "Acrobatics, trapeze, juggling and clowns."},
	{ID: "variety", About: "Magic, bubbles, stunts, or a mix of short acts of different kinds."},
	{ID: "puppetry", About: "Told with puppets, objects or shadows."},
	{ID: "reading", About: "Actors read a script aloud, usually a new play, with little or no set."},
	{ID: "experimental", About: "Performance art, and work that mixes forms or doesn't fit one."},
	{ID: Other, About: "The theatre's site doesn't say what kind of show it is yet."},
}

// Who says who a show is for or by.
var Who = []Type{
	{ID: "family", About: "Made for children, or for families together.", Who: true},
	{ID: "touring", About: "A visiting show that plays here for a few days and moves on.", Who: true},
	{ID: "youth", About: "Performed by children or teenagers.", Who: true},
	{ID: "college", About: "Performed by college or university students.", Who: true},
	{ID: "community", About: "Performed by volunteers from the area.", Who: true},
}

// PerformedBy is who the performers are. Professional is the usual case, so it isn't a tag.
var PerformedBy = []string{"professional", "community", "college", "youth"}

// Types are the ids a show's types can have: the kinds, and who it's for.
var Types = func() (ids []string) {
	for _, t := range slices.Concat(Kinds, Who) {
		if !slices.Contains(PerformedBy, t.ID) {
			ids = append(ids, t.ID)
		}
	}
	return ids
}()

// AboutTypes is one line for each tag, for the AI.
func AboutTypes(list []Type) string {
	var b strings.Builder
	for _, t := range list {
		fmt.Fprintf(&b, "  - %s: %s\n", t.ID, t.About)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// SetTypes replaces a show's types, and moves it off ones we no longer use.
func (s *Show) SetTypes(types []string) {
	var out []string
	for _, t := range types {
		if t == "sketch" {
			t = "comedy"
		}
		if slices.Contains(Types, t) && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	// "other" only means that nothing else is known.
	isKind := func(t string) bool {
		return t != Other && slices.ContainsFunc(Kinds, func(k Type) bool { return k.ID == t })
	}
	out = slices.DeleteFunc(out, func(t string) bool { return t == Other })
	if !slices.ContainsFunc(out, isKind) {
		out = append(out, Other)
	}
	s.Types = out
}

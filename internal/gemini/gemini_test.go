package gemini

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewmacheret/theatregator/internal/store"
)

func TestLimits(t *testing.T) {
	const good = `{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true},{"text":"{}"}]}}]}`
	var asked, listed []string
	badKey := false
	answer := func(model string) (int, string) { return 200, good }
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if badKey {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" {
			var ms []string
			for _, m := range listed {
				ms = append(ms, `{"name":"models/`+m+`","supportedGenerationMethods":["generateContent"]}`)
			}
			io.WriteString(w, `{"models":[`+strings.Join(ms, ",")+`]}`)
			return
		}
		model := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ":generateContent")
		asked = append(asked, model)
		status, body := answer(model)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer api.Close()

	today := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	ask := func(wantLeft int, wantAsked ...string) error {
		t.Helper()
		asked = nil
		// A new client each time, because each run is a new process.
		c := &Client{Limit: 4, Store: store.Folder(dir), Now: func() time.Time { return today }, Log: t.Logf, URL: api.URL}
		_, err := c.Ask("", "", nil)
		if !slices.Equal(asked, wantAsked) {
			t.Errorf("asked %q, want %q", asked, wantAsked)
		}
		if left, _ := c.Left(); left != wantLeft {
			t.Errorf("%d calls left, want %d", left, wantLeft)
		}
		return err
	}

	listed = slices.Clone(Models)
	if err := ask(3, Models[0]); err != nil {
		t.Error(err)
	}
	answer = func(model string) (int, string) {
		if model == Models[0] {
			return 429, `{"error":{"details":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]}}`
		}
		return 200, good
	}
	if err := ask(1, Models...); err != nil { // the failed call counts too
		t.Error(err)
	}
	if err := ask(0, Models[1]); err != nil { // the first model is used up today
		t.Error(err)
	}
	if err := ask(0); !errors.Is(err, ErrSpent) {
		t.Errorf("over the limit: %v", err)
	}

	today = today.AddDate(0, 0, 1)
	badKey = true
	var refused *RejectedError
	if err := ask(4); !errors.As(err, &refused) {
		t.Errorf("bad key: %v", err)
	}
	badKey = false

	// Google retired both of our models, and its newest isn't free.
	listed = []string{"gemini-5-flash-tts", "gemini-4.5-flash", "gemini-5-argon", "gemini-5-flash", "gemini-5-flash-preview"}
	answer = func(model string) (int, string) {
		if model == "gemini-5-flash" {
			return 429, "Quota exceeded, limit: 0, model: gemini-5-flash"
		}
		return 200, good
	}
	if err := ask(2, "gemini-5-flash", "gemini-4.5-flash"); err != nil {
		t.Error(err)
	}
	today = today.AddDate(0, 0, 1)
	if err := ask(3, "gemini-4.5-flash"); err != nil { // it remembers which one worked
		t.Error(err)
	}
	listed = nil // the list is down
	if err := ask(2, Models[0]); err != nil {
		t.Error(err)
	}

	today = today.AddDate(0, 0, 1)
	listed = Models
	answer = func(string) (int, string) { return 404, "gone" }
	if err := ask(0, Models...); !errors.As(err, &refused) {
		t.Errorf("no models left: %v", err)
	}
}

// TestOverloaded checks that a model that's overloaded is left alone for the rest of the run.
func TestOverloaded(t *testing.T) {
	var asked []string
	down := map[string]bool{Models[0]: true}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.WriteHeader(500) // so it only knows our models
			return
		}
		model := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ":generateContent")
		asked = append(asked, model)
		if down[model] {
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"{}"}]}}]}`)
	}))
	defer api.Close()
	dir := t.TempDir()
	client := func() *Client {
		return &Client{Limit: 20, Store: store.Folder(dir), Now: func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }, Log: t.Logf, URL: api.URL}
	}
	c := client()
	ask := func(works bool, want ...string) {
		t.Helper()
		asked = nil
		if _, err := c.Ask("", "", nil); (err == nil) != works {
			t.Error(err)
		}
		if !slices.Equal(asked, want) {
			t.Errorf("asked %q, want %q", asked, want)
		}
	}
	ask(true, Models...)
	ask(true, Models[1])
	down[Models[1]] = true
	ask(false, Models[1])
	if left, _ := c.Left(); left == 0 {
		t.Error("gave up for the day")
	}
	down = nil
	ask(true, Models[0]) // both had failed, so they get another chance
	down = map[string]bool{Models[0]: true}
	ask(true, Models...)
	c = client()
	ask(true, Models...) // a new run starts over
}

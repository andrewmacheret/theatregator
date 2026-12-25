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

	"github.com/andrewmacheret/seattle-shows/internal/store"
)

func TestLimits(t *testing.T) {
	const good = `{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true},{"text":"{}"}]}}]}`
	var asked []string
	answer := func(model string) (int, string) { return 200, good }
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		c := &Client{Limit: 4, Store: store.Folder(dir), Now: func() time.Time { return today }, Log: t.Logf, URL: api.URL + "/"}
		_, err := c.Ask("", "", nil)
		if !slices.Equal(asked, wantAsked) {
			t.Errorf("asked %q, want %q", asked, wantAsked)
		}
		if left, _ := c.Left(); left != wantLeft {
			t.Errorf("%d calls left, want %d", left, wantLeft)
		}
		return err
	}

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
	answer = func(string) (int, string) { return 403, "bad key" }
	var refused *RejectedError
	if err := ask(3, Models[0]); !errors.As(err, &refused) {
		t.Errorf("bad key: %v", err)
	}
}

// Package gemini asks Google's Gemini models for JSON, within a daily limit.
package gemini

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewmacheret/theatregator/internal/store"
)

// Models we know do well, in the order we try them. When Google retires them, we try its others.
var Models = []string{"gemini-4-hydrogen", "gemini-3.5-flash-lite"}

const (
	usageFile = "gemini.json"
	timeout   = 100 * time.Second
	badDays   = 30 // days before trying a model that's retired or not free again
)

var (
	// ErrSpent means there are no calls left today.
	ErrSpent = errors.New("no Gemini calls left today")
	version  = regexp.MustCompile(`^gemini-(\d+(?:\.\d+)?)-`)
	special  = regexp.MustCompile(`tts|live|image|audio|video|embed|robotic|computer|translate|preview|exp|latest|-\d{3,}$`)
	notFree  = regexp.MustCompile(`limit: 0\b`)
	daily    = regexp.MustCompile(`(?i)per ?day|perday|daily|\bRPD\b`)
)

// RejectedError means Google refused the key or the request, so trying again won't help.
type RejectedError struct{ Reason string }

func (e *RejectedError) Error() string { return "Gemini refused the request: " + e.Reason }

// usage counts calls. Google's limits reset at midnight Pacific.
type usage struct {
	Day   string          `json:"day"`
	Calls int             `json:"calls"`
	Spent map[string]bool `json:"spent,omitempty"` // models that can't be used again today

	Bad  map[string]string `json:"bad,omitempty"`  // models that are retired or not free, and the day we found out
	Last string            `json:"last,omitempty"` // the last model that answered
}

type Client struct {
	Key   string
	Limit int // the most calls a day
	Store store.Store
	Now   func() time.Time // in Seattle time
	Log   func(string, ...any)
	URL   string // for tests

	models []string
	down   map[string]bool // models that were overloaded or too slow in this run
}

type Reply struct {
	Text   string
	Model  string
	Input  int
	Output int // with thinking
}

func (c *Client) usage() (*usage, error) {
	u := &usage{}
	b, err := c.Store.Get(usageFile)
	if err != nil {
		return nil, err
	}
	if b != nil {
		if err := json.Unmarshal(b, u); err != nil {
			return nil, err
		}
	}
	if day := c.Now().Format(time.DateOnly); u.Day != day {
		*u = usage{Day: day, Bad: u.Bad, Last: u.Last}
	}
	if u.Spent == nil {
		u.Spent = map[string]bool{}
	}
	if u.Bad == nil {
		u.Bad = map[string]string{}
	}
	old := c.Now().AddDate(0, 0, -badDays).Format(time.DateOnly)
	maps.DeleteFunc(u.Bad, func(_, day string) bool { return day <= old })
	return u, nil
}

func (c *Client) save(u *usage) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return c.Store.Put(usageFile, b, "application/json", "")
}

// Left is how many calls today still allows.
func (c *Client) Left() (int, error) {
	u, err := c.usage()
	if err != nil {
		return 0, err
	}
	if c.models != nil && !slices.ContainsFunc(c.models, u.usable) {
		return 0, nil
	}
	return max(0, c.Limit-u.Calls), nil
}

func (u *usage) usable(model string) bool { return !u.Spent[model] && u.Bad[model] == "" }

// choose lists the models to try: the ones we know, then the last that worked, then Google's others,
// newest first. Asking for the list doesn't count as a call.
func (c *Client) choose(u *usage) error {
	if c.models != nil {
		return nil
	}
	have, status, err := c.list()
	if status == 400 || status == 401 || status == 403 {
		return &RejectedError{err.Error()}
	}
	if err != nil {
		c.Log("can't list Gemini's models: %v", err)
		c.models = slices.Clone(Models)
		if u.Last != "" && !slices.Contains(Models, u.Last) {
			c.models = append(c.models, u.Last)
		}
		return nil
	}
	slices.SortStableFunc(have, func(a, b string) int {
		light := func(m string) int { // the free tier is mostly these
			if strings.Contains(m, "flash") || strings.Contains(m, "lite") {
				return 1
			}
			return 0
		}
		return cmp.Or(light(b)-light(a), cmp.Compare(versionOf(b), versionOf(a)))
	})
	c.models = []string{}
	for _, m := range slices.Concat(Models, []string{u.Last}, have) {
		if slices.Contains(have, m) && !slices.Contains(c.models, m) {
			c.models = append(c.models, m)
		}
	}
	return nil
}

func versionOf(model string) float64 {
	m := version.FindStringSubmatch(model)
	if m == nil {
		return 0
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

// list gets the names of the general models Google has now.
func (c *Client) list() ([]string, int, error) {
	b, status, err := c.send("GET", c.base()+"?pageSize=1000", nil)
	if err != nil {
		return nil, status, err
	}
	var out struct {
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, status, err
	}
	var names []string
	for _, m := range out.Models {
		n := strings.TrimPrefix(m.Name, "models/")
		if strings.HasPrefix(n, "gemini-") && !special.MatchString(n) && slices.Contains(m.Methods, "generateContent") {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil, status, errors.New("no models in the list")
	}
	return names, status, nil
}

// Ask gets JSON from the first model that answers.
func (c *Client) Ask(system, user string, schema any) (*Reply, error) {
	u, err := c.usage()
	if err != nil {
		return nil, err
	}
	if u.Calls >= c.Limit {
		return nil, ErrSpent
	}
	if err := c.choose(u); err != nil {
		return nil, err
	}
	last := ErrSpent
	tried, refused := 0, 0
	if c.down == nil || !slices.ContainsFunc(c.models, func(m string) bool { return u.usable(m) && !c.down[m] }) {
		c.down = map[string]bool{} // they all failed, so give each another chance
	}
	for _, model := range c.models {
		if !u.usable(model) || c.down[model] {
			continue
		}
		if u.Calls >= c.Limit {
			break
		}
		// Count the call before making it, so a crash can't lose track.
		u.Calls++
		if err := c.save(u); err != nil {
			return nil, err
		}
		r, status, err := c.call(model, system, user, schema)
		if err == nil {
			c.Log("Gemini %s: %d tokens in, %d out, call %d today", model, r.Input, r.Output, u.Calls)
			if u.Last != model {
				u.Last = model
				return r, c.save(u)
			}
			return r, nil
		}
		c.Log("Gemini %s failed: %v", model, err)
		last = err
		tried++
		switch tooMany := status == http.StatusTooManyRequests; {
		case status == 404 || tooMany && notFree.MatchString(err.Error()):
			u.Bad[model] = c.Now().Format(time.DateOnly)
			refused++
		case status == 400 || status == 401 || status == 403:
			u.Spent[model] = true
			refused++
		case tooMany && daily.MatchString(err.Error()):
			u.Spent[model] = true
		case status == 0 || status >= 500 || errors.Is(err, context.DeadlineExceeded):
			c.down[model] = true
			continue
		default:
			continue
		}
		if err := c.save(u); err != nil {
			return nil, err
		}
	}
	if tried > 0 && refused == tried {
		return nil, &RejectedError{fmt.Sprintf("none of its models would answer. The last one said: %v", last)}
	}
	return nil, last
}

func (c *Client) call(model, system, user string, schema any) (*Reply, int, error) {
	type part struct {
		Text    string `json:"text"`
		Thought bool   `json:"thought,omitempty"`
	}
	type content struct {
		Role  string `json:"role,omitempty"`
		Parts []part `json:"parts"`
	}
	body, err := json.Marshal(map[string]any{
		"systemInstruction": content{Parts: []part{{Text: system}}},
		"contents":          []content{{"user", []part{{Text: user}}}},
		"generationConfig":  map[string]any{"responseMimeType": "application/json", "responseJsonSchema": schema},
	})
	if err != nil {
		return nil, 0, err
	}
	b, status, err := c.send("POST", c.base()+"/"+model+":generateContent", body)
	if err != nil {
		return nil, status, err
	}
	var out struct {
		Candidates []struct {
			Content      content `json:"content"`
			FinishReason string  `json:"finishReason"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, 200, err
	}
	if len(out.Candidates) == 0 {
		return nil, 200, errors.New("no answer in the reply")
	}
	r := &Reply{Model: model, Input: out.UsageMetadata.PromptTokenCount, Output: out.UsageMetadata.CandidatesTokenCount + out.UsageMetadata.ThoughtsTokenCount}
	for _, p := range out.Candidates[0].Content.Parts {
		if !p.Thought {
			r.Text += p.Text
		}
	}
	if !json.Valid([]byte(r.Text)) {
		return nil, 200, fmt.Errorf("the answer isn't JSON (finish reason %s)", out.Candidates[0].FinishReason)
	}
	return r, 200, nil
}

func (c *Client) base() string {
	return cmp.Or(c.URL, "https://generativelanguage.googleapis.com/v1beta/models")
}

// send makes one request. Its error has Google's message when the status isn't 200.
func (c *Client) send(method, url string, body []byte) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.Key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, res.StatusCode, err
	}
	if res.StatusCode != 200 {
		return nil, res.StatusCode, fmt.Errorf("HTTP %d: %.1000s", res.StatusCode, squash(b))
	}
	return b, 200, nil
}

func squash(b []byte) string { return strings.Join(strings.Fields(string(b)), " ") }

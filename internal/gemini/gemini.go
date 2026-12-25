// Package gemini asks Google's Gemini models for JSON, within a daily limit.
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/andrewmacheret/seattle-shows/internal/store"
)

// Models in the order we try them.
var Models = []string{"gemini-4-hydrogen", "gemini-3.5-flash-lite"}

const (
	usageFile = "gemini.json"
	timeout   = 100 * time.Second
)

var (
	// ErrSpent means there are no calls left today.
	ErrSpent = errors.New("no Gemini calls left today")
	daily    = regexp.MustCompile(`(?i)per ?day|perday|daily|\bRPD\b`)
)

// RejectedError means Google refused the key or the request, so trying again won't help.
type RejectedError struct{ Reason string }

func (e *RejectedError) Error() string { return "Gemini refused the request: " + e.Reason }

// usage counts calls. Google's limits reset at midnight Pacific.
type usage struct {
	Day   string          `json:"day"`
	Calls int             `json:"calls"`
	Spent map[string]bool `json:"spent,omitempty"` // models that said their daily limit is used up
}

type Client struct {
	Key   string
	Limit int // the most calls a day
	Store store.Store
	Now   func() time.Time // in Seattle time
	Log   func(string, ...any)
	URL   string // for tests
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
		*u = usage{Day: day}
	}
	if u.Spent == nil {
		u.Spent = map[string]bool{}
	}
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
	if err != nil || len(u.Spent) >= len(Models) {
		return 0, err
	}
	return max(0, c.Limit-u.Calls), nil
}

// Ask gets JSON from the first model that answers.
func (c *Client) Ask(system, user string, schema any) (*Reply, error) {
	u, err := c.usage()
	if err != nil {
		return nil, err
	}
	last := ErrSpent
	for _, model := range Models {
		if u.Spent[model] {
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
			return r, nil
		}
		c.Log("Gemini %s failed: %v", model, err)
		last = err
		if status == http.StatusTooManyRequests && daily.MatchString(err.Error()) {
			u.Spent[model] = true
			if err := c.save(u); err != nil {
				return nil, err
			}
		}
		if status == 400 || status == 401 || status == 403 {
			return nil, &RejectedError{err.Error()}
		}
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
	base := c.URL
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta/models/"
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", base+model+":generateContent", bytes.NewReader(body))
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
		return nil, res.StatusCode, fmt.Errorf("HTTP %d: %.500s", res.StatusCode, squash(b))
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

func squash(b []byte) string { return strings.Join(strings.Fields(string(b)), " ") }

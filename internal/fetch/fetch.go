// Package fetch is a polite HTTP client that can keep what it fetches: it obeys robots.txt, spaces
// out requests to each host, and stops asking a host that refuses.
package fetch

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/temoto/robotstxt"
)

const (
	UserAgent = "theatregator/1.0 (+https://andrewmacheret.com/projects/theatregator)"
	agentName = "theatregator"
	maxBody   = 16 << 20
)

// Hosts that block or challenge scripts or whose robots.txt disallows everything, plus
// NWTheatre, which asks AI crawlers to stay away. The last two only block AWS.
var offLimits = []string{
	"ludus.com", "thundertix.com", "spektrix.com", "ovationtix.com", "zeffy.com", "nwtheatre.org",
	"online.seattleidf.org", "eseteatro.org",
}

var (
	ErrOffLimits = errors.New("off limits: host blocks or disallows bots")
	ErrRobots    = errors.New("disallowed by robots.txt")
	ErrRefused   = errors.New("host refused an earlier request")
	ErrNotSaved  = errors.New("no saved copy")
	userAgent    = regexp.MustCompile(`(?im)^(\x{FEFF}?[ \t]*user-agent[ \t]*:[ \t]*)([a-z_-]*)[^\r\n]*`)
	challenge    = regexp.MustCompile(`(?i)cf_chl_opt|<title>\s*(just a moment|attention required)|px-captcha|<title>\s*bot verification`)
)

type Page struct {
	URL       string    `json:"url"`
	Final     string    `json:"final"`
	Status    int       `json:"status"`
	Type      string    `json:"type"`
	Challenge bool      `json:"challenge,omitempty"`
	Fetched   time.Time `json:"fetched"`
	Body      []byte    `json:"-"`
}

type host struct {
	mu        sync.Mutex
	robots    *robotstxt.Group
	robotsErr error
	loaded    bool
	last      time.Time
	refused   bool
}

type Client struct {
	Dir     string // where to keep pages, or "" not to
	Offline bool   // only use pages in Dir
	Delay   time.Duration
	http    *http.Client
	mu      sync.Mutex
	hosts   map[string]*host
}

func New(dir string, delay time.Duration) *Client {
	c := &Client{
		Dir: dir, Delay: delay, hosts: map[string]*host{},
		http: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if OffLimits(req.URL.Hostname()) {
					return ErrOffLimits
				}
				if len(via) >= 10 {
					return errors.New("too many redirects")
				}
				return nil
			},
		},
	}
	if dir != "" {
		c.loadRefusals()
	}
	return c
}

// loadRefusals remembers hosts that turned an earlier run away.
func (c *Client) loadRefusals() {
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		p := Page{}
		if json.Unmarshal(b, &p) != nil || !p.refused() {
			continue
		}
		for _, raw := range []string{p.URL, p.Final} {
			if u, err := url.Parse(raw); err == nil {
				c.hostFor(u.Host).refused = true
			}
		}
	}
}

func (p *Page) refused() bool { return p.Status == 403 || p.Status == 429 || p.Challenge }

func OffLimits(h string) bool {
	h = strings.ToLower(h)
	for _, d := range offLimits {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

func (c *Client) hostFor(name string) *host {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.hosts[name]
	if h == nil {
		h = &host{}
		c.hosts[name] = h
	}
	return h
}

func (c *Client) do(u string, limit int64) (*http.Response, []byte, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.5")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, limit))
	return res, b, err
}

func (c *Client) loadRobots(h *host, origin string) {
	h.loaded = true
	res, b, err := c.do(origin+"/robots.txt", 512<<10)
	h.last = time.Now()
	if err != nil {
		h.robotsErr = fmt.Errorf("robots.txt unreachable: %w", err)
		return
	}
	if res.StatusCode >= 500 {
		h.robotsErr = fmt.Errorf("robots.txt returned %d", res.StatusCode)
		return
	}
	// Some sites answer with an HTML "not found" page and a 200.
	if res.StatusCode != 200 || strings.HasPrefix(strings.TrimSpace(string(b)), "<") {
		return
	}
	if r, err := robotstxt.FromBytes(onlyOurs(b)); err == nil {
		h.robots = r.FindGroup(agentName)
	}
}

// onlyOurs renames the other bots in a robots.txt. The parser matches the start of our name, so without
// this it takes rules for "The Intraformant" as ours.
func onlyOurs(robots []byte) []byte {
	return userAgent.ReplaceAllFunc(robots, func(line []byte) []byte {
		m := userAgent.FindSubmatch(line)
		switch name := string(m[2]); {
		case name == "": // like *
			return line
		case strings.EqualFold(name, agentName):
			return append(bytes.Clone(m[1]), agentName...)
		}
		return append(bytes.Clone(m[1]), "another-bot"...)
	})
}

// Get returns a saved page if there is one, otherwise fetches it.
func (c *Client) Get(raw string) (*Page, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("bad url: " + raw)
	}
	u.Fragment = ""
	if OffLimits(u.Hostname()) {
		return nil, ErrOffLimits
	}
	sum := sha256.Sum256([]byte(u.String()))
	base := filepath.Join(c.Dir, hex.EncodeToString(sum[:10]))
	if c.Dir != "" {
		if m, err := os.ReadFile(base + ".json"); err == nil {
			p := &Page{}
			if json.Unmarshal(m, p) == nil {
				p.Body, _ = os.ReadFile(base + ".body")
				return p, nil
			}
		}
	}
	if c.Offline {
		return nil, ErrNotSaved
	}

	h := c.hostFor(u.Host)
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.loaded {
		c.loadRobots(h, u.Scheme+"://"+u.Host)
	}
	if h.robotsErr != nil {
		return nil, h.robotsErr
	}
	if h.refused {
		return nil, ErrRefused
	}
	delay := c.Delay
	if h.robots != nil {
		if !h.robots.Test(u.RequestURI()) {
			return nil, ErrRobots
		}
		delay = max(delay, min(h.robots.CrawlDelay, 15*time.Second))
	}
	time.Sleep(time.Until(h.last.Add(delay)))
	res, b, err := c.do(u.String(), maxBody)
	h.last = time.Now()
	if errors.Is(err, ErrOffLimits) {
		return nil, ErrOffLimits
	}
	if err != nil {
		return nil, err
	}
	p := &Page{
		URL: u.String(), Final: res.Request.URL.String(), Status: res.StatusCode,
		Type: res.Header.Get("Content-Type"), Fetched: time.Now(), Body: b,
	}
	p.Challenge = challenge.Match(b[:min(len(b), 20000)])
	h.refused = p.refused()
	if c.Dir == "" {
		return p, nil
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return nil, err
	}
	m, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(base+".body", b, 0o644); err != nil {
		return nil, err
	}
	return p, os.WriteFile(base+".json", m, 0o644)
}

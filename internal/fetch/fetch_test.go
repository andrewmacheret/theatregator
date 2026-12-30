package fetch

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRobots(t *testing.T) {
	const everyone = "User-agent: *\nDisallow: /private\n"
	for _, tt := range []struct {
		name, robots string
		show         error // what reading /show gives
		private      error // and /private
	}{
		{"everyone", everyone, nil, ErrRobots},
		{"a bot whose name starts like ours", everyone + "\nUser-agent: The Intraformant\nDisallow: /\n", nil, ErrRobots},
		{"with Windows line endings", "User-Agent: the\r\nDisallow: /\r\n\r\nUser-agent: *\r\nDisallow: /private\r\n", nil, ErrRobots},
		{"us", everyone + "\nUser-agent: Theatregator\nDisallow: /show\n", ErrRobots, nil},
		{"us with a version", everyone + "\nuser-agent: theatregator/1.0 # hello\nDisallow: /show\n", ErrRobots, nil},
		{"us among others", "User-agent: The Intraformant\nUser-agent: theatregator\nDisallow: /\n", ErrRobots, ErrRobots},
		{"none", "", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					io.WriteString(w, tt.robots)
				}
			}))
			defer site.Close()
			c := New("", 0)
			for path, want := range map[string]error{"/show": tt.show, "/private": tt.private} {
				if _, err := c.Get(site.URL + path); !errors.Is(err, want) {
					t.Errorf("%s: got %v, want %v", path, err, want)
				}
			}
		})
	}
}

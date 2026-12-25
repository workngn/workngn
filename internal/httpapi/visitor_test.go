package httpapi

import (
	"fmt"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestVisitor(t *testing.T) {
	t.Parallel()
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("fd00::/8")}
	for name, test := range map[string]struct {
		from      string
		forwarded []string
		trusted   []netip.Prefix
		want      string
	}{
		"nobody is trusted":                  {"127.0.0.1:5000", []string{"203.0.113.7"}, nil, "127.0.0.1"},
		"a stranger can't invent an address": {"198.51.100.9:5000", []string{"203.0.113.7"}, trusted, "198.51.100.9"},
		"through the program in front":       {"127.0.0.1:5000", []string{"203.0.113.7"}, trusted, "203.0.113.7"},
		"what the visitor wrote in front":    {"127.0.0.1:5000", []string{"192.0.2.1, 203.0.113.7"}, trusted, "203.0.113.7"},
		"a visitor who names a trusted one":  {"127.0.0.1:5000", []string{"172.16.0.1, 203.0.113.7"}, trusted, "203.0.113.7"},
		"the header twice":                   {"127.0.0.1:5000", []string{"192.0.2.1", "203.0.113.7"}, trusted, "203.0.113.7"},
		"two programs in a row":              {"127.0.0.1:5000", []string{"192.0.2.1, 203.0.113.7, 172.18.0.1"}, trusted, "203.0.113.7"},
		"IPv6":                               {"[fd00::1]:5000", []string{"2001:db8::7"}, trusted, "2001:db8::7"},
		"IPv4 written as IPv6":               {"[::ffff:127.0.0.1]:5000", []string{"::ffff:203.0.113.7"}, trusted, "203.0.113.7"},
		"with a port":                        {"127.0.0.1:5000", []string{"203.0.113.7:61000"}, trusted, "203.0.113.7"},
		"IPv6 with a port":                   {"127.0.0.1:5000", []string{"[2001:db8::7]:61000"}, trusted, "2001:db8::7"},
		"no header":                          {"127.0.0.1:5000", nil, trusted, "127.0.0.1"},
		"an empty header":                    {"127.0.0.1:5000", []string{""}, trusted, "127.0.0.1"},
		"not an address":                     {"127.0.0.1:5000", []string{"203.0.113.7, unknown"}, trusted, "127.0.0.1"},
		"not an address behind another":      {"127.0.0.1:5000", []string{"203.0.113.7, unknown, 172.18.0.1"}, trusted, "172.18.0.1"},
		"only trusted ones":                  {"127.0.0.1:5000", []string{"172.18.0.9, 172.18.0.1"}, trusted, "172.18.0.9"},
	} {
		r := &http.Request{RemoteAddr: test.from, Header: http.Header{"X-Forwarded-For": test.forwarded}}
		if got := (server{trusted: test.trusted}).visitor(r); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}

// One visitor who guesses passwords must not make everyone else wait, and can't get around the limit by
// inventing addresses. The browser here plays the program in front, which adds the last address.
func TestVisitorsBehindAProxyHaveTheirOwnLimit(t *testing.T) {
	t.Parallel()
	browser := newBrowserWithBeat(t, false, time.Second, func(s *server) { s.trusted = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")} })
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	guess := func(n, status int) {
		t.Helper()
		browser.header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d, 203.0.113.7", n))
		browser.expect("POST", "/api/v1/session", fmt.Sprintf(`{"email":"nobody%d@example.com","password":"a wrong password"}`, n), status, "")
	}
	for n := range 20 {
		guess(n, 401)
	}
	guess(20, 429)
	browser.header.Set("X-Forwarded-For", "203.0.113.8")
	browser.expect("POST", "/api/v1/session", anaSignIn, 200, "Ana")
}

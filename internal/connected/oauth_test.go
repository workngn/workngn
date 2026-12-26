package connected

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"workbench/internal/connectedtest"
)

// A tool names its service, and the service names its addresses. None of them may lead inside or somewhere else.
func TestAServiceLeadsNowhereElse(t *testing.T) {
	t.Parallel()
	inside := (&connectedtest.Tool{}).Start(t) // not on the administrator's list
	_, port, _ := strings.Cut(inside.Address.String(), ":")
	places := []string{inside.URL(), "https://localhost:" + port + "/x", "https://user@" + inside.Address.String(), "javascript:alert(1)", "https://example.com/#x", ""}
	for path, names := range map[string][]string{
		"/about": {"authorization_servers", "resource"}, "/.well-known/oauth-authorization-server": {"issuer", "authorization_endpoint", "token_endpoint", "registration_endpoint"},
	} {
		for _, name := range names {
			for _, place := range places {
				if place == places[1] && name == "authorization_endpoint" {
					continue // only the browser goes there
				}
				tool := (&connectedtest.Tool{SignIn: &connectedtest.SignIn{Change: func(at string, answer map[string]any) {
					if at != path {
						return
					}
					answer[name] = place
					if name == "authorization_servers" {
						answer[name] = []string{place}
					}
				}}}).Start(t)
				ask, at := to(tool)
				open, _, problem := ask.begin(t.Context(), target{address: at.address}, homeAt("http://127.0.0.1:1"), nil, false)
				if problem == Works && name == "token_endpoint" { // a name is only looked up when it's asked
					_, problem = ask.tokens(t.Context(), open.Grant, url.Values{})
				}
				if problem == Works {
					t.Errorf("%s may be %q", name, place)
				}
			}
		}
	}
	other := (&connectedtest.Tool{}).Start(t)
	tool := (&connectedtest.Tool{Reply: func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL(), http.StatusTemporaryRedirect)
	}}).Start(t)
	ask := client{local: []netip.AddrPort{tool.Address, other.Address}}
	if got, problem := ask.tokens(t.Context(), grant{TokenAt: tool.URL(), Local: true}, url.Values{"code": {"x"}}); problem == Works {
		t.Errorf("%+v", got)
	}
	ask.revoke(t.Context(), grant{RevokeAt: tool.URL(), Local: true, Access: "x"})
	if _, problem := ask.tokens(t.Context(), grant{TokenAt: tool.URL()}, url.Values{}); problem != Unreachable {
		t.Errorf("a public tool's service is inside: %q", problem)
	}
	if len(inside.Requests())+len(other.Requests()) != 0 || len(tool.Requests()) != 2 {
		t.Error("a request went on")
	}
}

func TestWhatAToolIsPartOf(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"https://a.example.com/mcp/one": true, "https://A.example.com:443/mcp": true, "https://a.example.com/": true, "https://a.example.com": true,
		"https://a.example.com/mc": false, "https://a.example.com/other": false, "https://b.example.com/mcp": false, "http://a.example.com/mcp": false, "https://a.example.com:8443/mcp": false, "": false,
	} {
		tool, _ := url.Parse("https://a.example.com/mcp/one")
		if covers(name, tool) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}

func TestWhereWorkngnIs(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]home{
		"https://chat.example.com": {safe: true, public: true}, "https://chat.example.com:8443": {safe: true, public: true}, "https://203.0.114.7": {safe: true, public: true},
		"https://192.168.1.4": {safe: true}, "https://server.lan": {safe: true}, "https://server": {safe: true},
		"http://127.0.0.1:8080": {safe: true, here: true}, "http://localhost:8080": {safe: true, here: true}, "http://chat.example.com": {}, "http://192.168.1.4:8080": {},
	} {
		want.address = address
		if got := homeAt(address); got != want {
			t.Errorf("%+v", got)
		}
	}
}

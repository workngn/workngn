package connectedtest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Registered is a program that somebody registered at the service by hand.
type Registered struct{ ID, Secret, ReturnTo string }

// SignIn plays the service where people sign in for a tool. It says yes to everybody at once. Like strict real ones,
// it gives a new renewal each time, and ends the whole sign-in if an old one comes again.
type SignIn struct {
	Back    string                                   // the only address that it sends people back to
	Seconds int                                      // how long an access works. 0 says nothing about it
	Secret  bool                                     // it gives us a secret, and wants it
	Change  func(path string, answer map[string]any) // changes what the service says about itself
	Before  func(form url.Values)                    // runs before each answer about tokens
	Refuse  bool                                     // it renews nothing any more
	Return  func(back url.Values)                    // changes what the browser brings back
	Serve   func(path string) (map[string]any, bool) // more answers
	Only    *Registered                              // if set, it lets in no other program
	mu      sync.Mutex
	asked   []string
	client  map[string]any
	open    map[string]url.Values // what was asked for, by the code
	access  string
	renewal string
	all     []string // every secret so far
	renewed int
	ended   []string
}

func (s *SignIn) knows(access string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return access != "" && access == s.access
}

// Forget ends the access, but not its renewal.
func (s *SignIn) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = ""
}

// Secrets returns every code, access and renewal that it ever gave.
func (s *SignIn) Secrets() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.all...)
}

// Renewed says how often it was asked to renew the access.
func (s *SignIn) Renewed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.renewed
}

// Ended returns what we gave back.
func (s *SignIn) Ended() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ended...)
}

// Asked returns everything that it was asked, with what stood in it.
func (s *SignIn) Asked() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.asked, "\n")
}

func (s *SignIn) secret(kind string) string {
	text := kind + "-recognizable-" + rand.Text()
	s.all = append(s.all, text)
	return text
}

func (s *SignIn) serve(w http.ResponseWriter, r *http.Request, root string) {
	r.ParseForm()
	if r.URL.Path == "/token" && s.Before != nil {
		s.Before(r.PostForm)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	user, password, _ := r.BasicAuth()
	s.asked = append(s.asked, fmt.Sprint(r.URL, r.PostForm, user, password))
	if s.Only != nil {
		s.client = map[string]any{"client_id": s.Only.ID, "client_secret": s.Only.Secret, "redirect_uris": []any{s.Only.ReturnTo}}
	}
	say := func(status int, answer map[string]any) {
		if s.Change != nil {
			s.Change(r.URL.Path, answer)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(answer)
	}
	if s.Serve != nil {
		if answer, ok := s.Serve(r.URL.Path); ok {
			say(200, answer)
			return
		}
	}
	refuse := func(why string) { say(http.StatusBadRequest, map[string]any{"error": why}) }
	switch r.URL.Path {
	case "/about":
		say(200, map[string]any{"resource": root + "/mcp", "authorization_servers": []string{root}, "scopes_supported": []string{"errors:read", "errors:write"}})
	case "/.well-known/oauth-authorization-server":
		methods := []string{"none"}
		if s.Secret {
			methods = []string{"client_secret_basic"}
		}
		say(200, map[string]any{
			"issuer": root, "authorization_endpoint": root + "/authorize", "token_endpoint": root + "/token", "registration_endpoint": root + "/register",
			"revocation_endpoint": root + "/revoke", "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": methods,
			"scopes_supported": []string{"offline_access"}, "authorization_response_iss_parameter_supported": true,
		})
	case "/register":
		if s.Only != nil {
			say(http.StatusForbidden, map[string]any{"error": "access_denied"})
			return
		}
		s.client = map[string]any{}
		json.NewDecoder(r.Body).Decode(&s.client)
		s.client["client_id"] = "client-" + rand.Text()
		if s.Secret {
			s.client["client_secret"] = s.secret("client")
		}
		say(201, s.client)
	case "/authorize":
		ask := r.URL.Query()
		redirects, _ := s.client["redirect_uris"].([]any)
		if ask.Get("client_id") != s.client["client_id"] || len(redirects) != 1 || ask.Get("redirect_uri") != redirects[0] || ask.Get("redirect_uri") != s.Back || ask.Get("code_challenge_method") != "S256" || ask.Get("resource") != root+"/mcp" || ask.Get("scope") != "errors:read offline_access" {
			http.Error(w, "no", http.StatusBadRequest)
			return
		}
		if s.open == nil {
			s.open = map[string]url.Values{}
		}
		code := s.secret("code")
		s.open[code] = ask
		back := url.Values{"code": {code}, "state": {ask.Get("state")}, "iss": {root}}
		if s.Return != nil {
			s.Return(back)
		}
		http.Redirect(w, r, s.Back+"?"+back.Encode(), http.StatusFound) // never to an address from the request
	case "/token", "/revoke":
		name, secret := r.PostForm.Get("client_id"), any(nil)
		if user, password, ok := r.BasicAuth(); ok {
			name, secret = user, password
		}
		if name != s.client["client_id"] || secret != s.client["client_secret"] || len(r.URL.RawQuery) > 0 {
			refuse("invalid_client")
			return
		}
		if r.URL.Path == "/revoke" {
			s.ended = append(s.ended, r.PostForm.Get("token"))
			return
		}
		if r.PostForm.Get("resource") != root+"/mcp" {
			refuse("invalid_target")
			return
		}
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			ask, ok := s.open[r.PostForm.Get("code")]
			delete(s.open, r.PostForm.Get("code"))
			hash := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
			if !ok || ask.Get("redirect_uri") != r.PostForm.Get("redirect_uri") || ask.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) {
				refuse("invalid_grant")
				return
			}
		case "refresh_token":
			s.renewed++
			if s.Refuse || s.renewal == "" || r.PostForm.Get("refresh_token") != s.renewal {
				s.access, s.renewal = "", ""
				refuse("invalid_grant")
				return
			}
		default:
			refuse("unsupported_grant_type")
			return
		}
		s.access, s.renewal = s.secret("access"), s.secret("renewal")
		answer := map[string]any{"access_token": s.access, "token_type": "bearer", "refresh_token": s.renewal, "scope": "errors:read"}
		if s.Seconds > 0 {
			answer["expires_in"] = s.Seconds
		}
		say(200, answer)
	default:
		http.NotFound(w, r)
	}
}

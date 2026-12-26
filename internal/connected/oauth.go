package connected

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"workbench/internal/addresses"
)

// A tool can want a sign-in in the browser instead of a key. That is OAuth, as MCP describes it in its chapter on
// authorization, version 2026-07-28. The tool names the service that signs people in, and that service names its
// addresses. All of them come from a stranger, so each one is asked with the rules for a tool's own address: only
// over HTTPS, never inside our network, and never on to another address.

const answerOfService = 256 << 10 // bytes, for one answer

// service is where people sign in for a tool.
type service struct {
	Issuer    string   `json:"issuer"`
	Authorize string   `json:"authorization_endpoint"`
	Token     string   `json:"token_endpoint"`
	Register  string   `json:"registration_endpoint"`
	Revoke    string   `json:"revocation_endpoint"`
	Proofs    []string `json:"code_challenge_methods_supported"`
	Methods   []string `json:"token_endpoint_auth_methods_supported"`
	Scopes    []string `json:"scopes_supported"`
	SaysWho   bool     `json:"authorization_response_iss_parameter_supported"`
	Documents bool     `json:"client_id_metadata_document_supported"`
}

// resource is what a tool says about itself.
type resource struct {
	Name     string   `json:"resource"`
	Services []string `json:"authorization_servers"`
	Scopes   []string `json:"scopes_supported"`
}

// grant is what we keep of a sign-in. It is sealed as a whole. So nobody who can only change the database can have
// the access or its renewal sent to another address.
type grant struct {
	TokenAt, RevokeAt string
	Resource          string
	Client, Secret    string // who we are for the service. Most give no secret
	SecretIn          string // how the service wants the secret
	Local             bool   // the tool is in the administrator's own network, so its service may be there too
	Access, Renewal   string // Renewal is empty if the service gave none
	Expires           time.Time
}

func (grant) String() string { return "[hidden]" }

// question is one request to a service. It has a form, a value for JSON, or neither.
type question struct {
	address      string
	form         url.Values
	json         any
	user, secret string // for the header
	local        bool
}

// fetch asks once. Nothing of the answer is ever shown or logged.
func (c client) fetch(ctx context.Context, q question, into any) (status int, problem Problem) {
	how, kind, body := http.MethodGet, "", []byte(nil)
	switch {
	case q.form != nil:
		how, kind, body = http.MethodPost, "application/x-www-form-urlencoded", []byte(q.form.Encode())
	case q.json != nil:
		text, err := json.Marshal(q.json)
		if err != nil {
			return 0, Unclear
		}
		how, kind, body = http.MethodPost, "application/json", text
	}
	request, err := http.NewRequestWithContext(ctx, how, q.address, bytes.NewReader(body))
	if err != nil {
		return 0, Unclear
	}
	request.Header.Set("User-Agent", "Workngn")
	request.Header.Set("Accept", "application/json")
	if kind != "" {
		request.Header.Set("Content-Type", kind)
	}
	if q.secret != "" {
		request.SetBasicAuth(url.QueryEscape(q.user), url.QueryEscape(q.secret))
	}
	var sent atomic.Bool
	to := addresses.Connection{Encrypted: request.URL.Scheme == "https", Sent: &sent, Resolver: c.resolver, Roots: c.roots}
	if q.local {
		to.Local = c.local
	}
	pause := time.After(c.pause)
	reply, err := to.Client().Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 0, TooSlow
		}
		select { // as for a tool: the time must not tell which names lead inside
		case <-pause:
		case <-ctx.Done():
		}
		return 0, Unreachable
	}
	defer reply.Body.Close()
	text, err := io.ReadAll(io.LimitReader(reply.Body, answerOfService+1))
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return reply.StatusCode, TooSlow
	case err != nil:
		return reply.StatusCode, Unclear
	case reply.StatusCode == http.StatusTooManyRequests, reply.StatusCode == http.StatusServiceUnavailable:
		return reply.StatusCode, Busy
	case reply.StatusCode >= 500:
		return reply.StatusCode, Failing
	}
	if len(text) > answerOfService || into != nil && json.Unmarshal(text, into) != nil {
		return reply.StatusCode, Unclear
	}
	return reply.StatusCode, Works
}

// good checks an address that a stranger named. Where a name leads is checked at each connection.
func (c client) good(text string, local bool) (*url.URL, bool) {
	address, err := url.Parse(text)
	if err != nil || len(text) > 2000 || address.Hostname() == "" || address.User != nil || strings.Contains(text, "#") {
		return nil, false
	}
	if address.Scheme == "https" {
		return address, true
	}
	number, err := netip.ParseAddrPort(address.Host)
	return address, err == nil && address.Scheme == "http" && local && slices.Contains(c.local, number)
}

var challengePart = regexp.MustCompile(`(?i)(?:^|[\s,])(resource_metadata|scope)\s*=\s*(?:"([^"]*)"|([^\s,"]+))`)

// challenged reads what a tool said when it refused us.
func (t *talk) challenged(name string) string {
	for _, line := range t.challenge {
		for _, part := range challengePart.FindAllStringSubmatch(line, -1) {
			if strings.EqualFold(part[1], name) {
				return part[2] + part[3]
			}
		}
	}
	return ""
}

// describe finds out what the tool says about signing in. Ask the tool something first.
func (t *talk) describe(ctx context.Context) (resource, Problem) {
	tool, err := url.Parse(t.to.address)
	if err != nil {
		return resource{}, NoSignIn
	}
	places := []string{t.challenged("resource_metadata")}
	if places[0] == "" {
		root := tool.Scheme + "://" + tool.Host + "/.well-known/oauth-protected-resource"
		places = slices.Compact([]string{root + tool.EscapedPath(), root})
	}
	problem := NoSignIn
	for _, place := range places {
		if _, ok := t.good(place, t.local()); !ok {
			continue
		}
		var got resource
		status, wrong := t.fetch(ctx, question{address: place, local: t.local()}, &got)
		if wrong != Works && wrong != Unclear {
			problem = wrong
			continue
		}
		if wrong == Works && status == http.StatusOK && len(got.Services) > 0 && covers(got.Name, tool) {
			return got, Works
		}
	}
	return resource{}, problem
}

// covers says whether a tool is a part of what it says that it is. Otherwise it could ask us for access to another.
func covers(name string, tool *url.URL) bool {
	named, err := url.Parse(name)
	if err != nil || named.User != nil || named.RawQuery != "" || strings.Contains(name, "#") ||
		!strings.EqualFold(named.Scheme, tool.Scheme) || !strings.EqualFold(hostOf(named), hostOf(tool)) {
		return false
	}
	path := strings.TrimRight(named.EscapedPath(), "/")
	return path == tool.EscapedPath() || strings.HasPrefix(tool.EscapedPath(), path+"/") || path == ""
}

func hostOf(address *url.URL) string {
	port := address.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[strings.ToLower(address.Scheme)]
	}
	return net.JoinHostPort(address.Hostname(), port)
}

// serviceAt asks a service for its addresses. It must be exactly the one that the tool named.
func (c client) serviceAt(ctx context.Context, issuer string, local bool) (service, Problem) {
	at, ok := c.good(issuer, local)
	if !ok || at.RawQuery != "" {
		return service{}, NoSignIn
	}
	root, path := at.Scheme+"://"+at.Host, strings.TrimRight(at.EscapedPath(), "/")
	places := []string{root + "/.well-known/oauth-authorization-server" + path, root + "/.well-known/openid-configuration" + path}
	if path != "" {
		places = append(places, root+path+"/.well-known/openid-configuration")
	}
	problem := NoSignIn
	for _, place := range places {
		var got service
		status, wrong := c.fetch(ctx, question{address: place, local: local}, &got)
		if wrong != Works && wrong != Unclear {
			problem = wrong
			continue
		}
		if wrong != Works || status != http.StatusOK {
			continue
		}
		_, authorize := c.good(got.Authorize, local)
		_, token := c.good(got.Token, local)
		// Without S256, somebody who sees the answer of the service could use it.
		if got.Issuer != issuer || !authorize || !token || !slices.Contains(got.Proofs, "S256") {
			return service{}, NoSignIn
		}
		if _, ok := c.good(got.Register, local); !ok {
			got.Register = ""
		}
		if _, ok := c.good(got.Revoke, local); !ok {
			got.Revoke = ""
		}
		return got, Works
	}
	return service{}, problem
}

// home is where people open Workngn, and so where a service sends them back to.
type home struct {
	address string // without a slash at the end
	safe    bool   // HTTPS, or on this computer. The standard allows nothing else
	public  bool   // a service could read our description there
	here    bool   // on this computer
}

const (
	callbackPath = "/api/v1/tool-sign-in/callback"
	documentPath = "/api/v1/tool-sign-in/client.json"
)

func homeAt(address string) home {
	at, err := url.Parse(address)
	if err != nil || at.Hostname() == "" {
		return home{}
	}
	h := home{address: address}
	name := at.Hostname()
	number, wrong := netip.ParseAddr(name)
	h.here = name == "localhost" || wrong == nil && number.IsLoopback()
	h.safe = at.Scheme == "https" || h.here
	inside := slices.ContainsFunc([]string{".local", ".internal", ".lan", ".home", ".test", ".localhost", ".home.arpa"}, func(end string) bool { return strings.HasSuffix(name, end) })
	h.public = at.Scheme == "https" && !h.here && !inside && strings.Contains(name, ".") &&
		(wrong != nil || addresses.Allowed(netip.AddrPortFrom(number, 443), true, nil))
	return h
}

// Description says who we are. Services read it at our address, or get it when we register.
type Description struct {
	ID        string   `json:"client_id,omitempty"`
	Name      string   `json:"client_name"`
	Page      string   `json:"client_uri,omitempty"`
	Redirects []string `json:"redirect_uris"`
	Grants    []string `json:"grant_types"`
	Responses []string `json:"response_types"`
	Method    string   `json:"token_endpoint_auth_method"`
	Kind      string   `json:"application_type"`
}

func (h home) describe() Description {
	kind := "web"
	if h.here {
		kind = "native"
	}
	return Description{
		Name: "Workngn", Page: h.address, Redirects: []string{h.address + callbackPath}, Kind: kind,
		Grants: []string{"authorization_code", "refresh_token"}, Responses: []string{"code"}, Method: "none",
	}
}

// introduce gets us a name at a service. If somebody registered us there, that one counts. Otherwise it reads our
// description, or else we register there. Such a registration is for one sign-in only, so none is ever used at
// another service.
func (c client) introduce(ctx context.Context, at service, h home, local bool, program *Program) (name, secret, secretIn string, problem Problem) {
	if program != nil && program.Service == at.Issuer {
		return program.ID, program.Secret.Reveal(), methodOf(program.Secret.Reveal(), at), Works
	}
	us := h.describe()
	if at.Documents && h.public {
		return h.address + documentPath, "", "", Works
	}
	if at.Register == "" {
		return "", "", "", NotKnownThere
	}
	if len(at.Methods) > 0 && !slices.Contains(at.Methods, "none") {
		us.Method = "client_secret_basic"
		if !slices.Contains(at.Methods, us.Method) {
			us.Method = "client_secret_post"
		}
	}
	var got struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
		Method string `json:"token_endpoint_auth_method"`
	}
	status, problem := c.fetch(ctx, question{address: at.Register, json: us, local: local}, &got)
	switch {
	case problem != Works && problem != Unclear:
		return "", "", "", problem
	case problem == Unclear || status != http.StatusOK && status != http.StatusCreated || !isVisible(got.ID, 1, 2000) || got.Secret != "" && !isVisible(got.Secret, 1, 2000):
		return "", "", "", NotKnownThere
	}
	if got.Method == "" {
		got.Method = us.Method
	}
	if got.Method == "none" {
		got.Secret = ""
	}
	return got.ID, got.Secret, got.Method, Works
}

// isVisible says whether a text has only visible ASCII letters, and a length that we take.
func isVisible(text string, least, most int) bool {
	return len(text) >= least && len(text) <= most && !strings.ContainsFunc(text, func(letter rune) bool { return letter <= ' ' || letter > '~' })
}

// scopesFor chooses what to ask for: what the tool wants right now, or else all that it knows.
func scopesFor(challenge string, tool resource, at service) string {
	wanted := tool.Scopes
	if challenge != "" {
		wanted = strings.Fields(challenge)
	}
	var all []string
	for _, one := range wanted {
		if isVisible(one, 1, 200) && !strings.ContainsAny(one, `"\`) && len(all) < 100 {
			all = append(all, one)
		}
	}
	// This one lets us renew the access. Without any other, asking for it could mean asking for nothing else.
	if len(all) > 0 && slices.Contains(at.Scopes, "offline_access") && !slices.Contains(all, "offline_access") {
		all = append(all, "offline_access")
	}
	return strings.Join(all, " ")
}

// tokens asks for an access. It fills in the ones that come back.
func (c client) tokens(ctx context.Context, now grant, form url.Values) (grant, Problem) {
	form.Set("resource", now.Resource)
	var got struct {
		Access  string          `json:"access_token"`
		Kind    string          `json:"token_type"`
		Renewal string          `json:"refresh_token"`
		Expires json.RawMessage `json:"expires_in"`
		Error   string          `json:"error"`
	}
	asked := time.Now()
	status, problem := c.fetch(ctx, now.asks(now.TokenAt, form), &got)
	switch {
	case problem != Works:
		return grant{}, problem
	case got.Error == "temporarily_unavailable" || got.Error == "server_error" || got.Error == "slow_down":
		return grant{}, Busy
	case got.Error != "" && got.Access == "": // some say it with status 200
		return grant{}, SignInEnded
	// The hider can't find a shorter one.
	case status != http.StatusOK || !strings.EqualFold(got.Kind, "Bearer") || !isVisible(got.Access, 8, 8000) || got.Renewal != "" && !isVisible(got.Renewal, 1, 8000):
		return grant{}, Unclear
	}
	now.Access, now.Expires = got.Access, time.Time{}
	if got.Renewal != "" { // otherwise the one before still counts
		now.Renewal = got.Renewal
	}
	if seconds, err := strconv.ParseFloat(strings.Trim(string(got.Expires), `"`), 64); err == nil && seconds > 0 && seconds < 1e9 {
		now.Expires = asked.Add(time.Duration(seconds * float64(time.Second)))
	}
	return now, Works
}

// asks says who we are in the way that the service wants.
func (g grant) asks(address string, form url.Values) question {
	q := question{address: address, form: form, local: g.Local}
	switch {
	case g.Secret == "":
		form.Set("client_id", g.Client)
	case g.SecretIn == "client_secret_post":
		form.Set("client_id", g.Client)
		form.Set("client_secret", g.Secret)
	default:
		q.user, q.secret = g.Client, g.Secret
	}
	return q
}

func (c client) renew(ctx context.Context, old grant) (grant, Problem) {
	return c.tokens(ctx, old, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {old.Renewal}})
}

// revoke ends an access at the service, if that offers it. Nobody waits for the result.
func (c client) revoke(ctx context.Context, old grant) {
	if old.RevokeAt == "" {
		return
	}
	for _, one := range []struct{ token, kind string }{{old.Renewal, "refresh_token"}, {old.Access, "access_token"}} {
		if one.token != "" {
			c.fetch(ctx, old.asks(old.RevokeAt, url.Values{"token": {one.token}, "token_type_hint": {one.kind}}), nil)
		}
	}
}

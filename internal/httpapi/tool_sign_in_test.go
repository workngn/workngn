package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/connected"
	"workbench/internal/connectedtest"
)

// goes opens an address like a browser, but stays where it is if that sends it on.
func (b *browser) goes(address string) (status int, to, body string) {
	b.t.Helper()
	request, err := http.NewRequestWithContext(b.t.Context(), "GET", address, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	stays := http.Client{Jar: b.client.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if strings.HasPrefix(address, b.address+"/") {
		stays.Transport = b.client.Transport
	}
	reply, err := stays.Do(request)
	if err != nil {
		b.t.Fatal(err)
	}
	defer reply.Body.Close()
	var text strings.Builder
	reply.Write(&text)
	return reply.StatusCode, reply.Header.Get("Location"), text.String()
}

// leaves begins a sign-in and says yes at the service. It returns the address that brings the person back.
func (b *browser) leaves(tool string) (back string) {
	b.t.Helper()
	return b.leavesWith(tool, `{"page":"`+b.address+`"}`)
}

func (b *browser) leavesWith(tool, asks string) (back string) {
	b.t.Helper()
	var begun api.ToolSignIn
	reply := b.read("POST", tool+"/sign-in", asks)
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &begun); err != nil || begun.Address == nil {
		b.t.Fatal(reply)
	}
	status, back, body := b.goes(*begun.Address)
	if status != http.StatusFound || !strings.HasPrefix(back, b.address+"/api/v1/tool-sign-in/callback?") {
		b.t.Fatalf("the service: %s", body)
	}
	return back
}

// newSignInTool connects a tool that wants a sign-in.
func newSignInTool(t *testing.T, sign *connectedtest.SignIn) (ana, bo *browser, one string) {
	t.Helper()
	ana, bo, acme, _ := twoInAcme(t)
	sign.Back = ana.address + "/api/v1/tool-sign-in/callback"
	ana.tool.SignIn = sign
	tool := ana.askTool("POST", acme+"/connected-tools", `{"name":"Sentry","address":"`+ana.tool.URL()+`"}`, "201")
	return ana, bo, acme + "/connected-tools/" + tool.Id
}

func signInOfTool(tool api.ConnectedTool) string {
	if tool.SignIn == nil {
		return ""
	}
	return string(*tool.SignIn)
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

func TestSigningInAtATool(t *testing.T) {
	log := captureLog(t) // for the whole program, so this test runs alone
	c := newCallers(t)
	ana, sign := c.ana, &connectedtest.SignIn{Secret: true, Seconds: 3600}
	sign.Back = ana.address + "/api/v1/tool-sign-in/callback"
	ana.tool.SignIn = sign
	tool := ana.askTool("PUT", c.one()+"/key", `{}`, "200")
	if tool = ana.askTool("POST", c.one()+"/check", "", "200"); signInOfTool(tool) != "offered" || !strings.Contains(*tool.Problem, "sign in there") {
		t.Fatalf("%+v", tool)
	}
	back := ana.leaves(c.one())
	status, to, reply := ana.goes(back)
	if status != http.StatusSeeOther || to != ana.address+"/w/"+c.acme[strings.LastIndex(c.acme, "/")+1:]+"/tools#sign-in=done."+c.tool {
		t.Fatal(reply)
	}
	if status, _, _ := ana.goes(back); status != http.StatusBadRequest {
		t.Error("it worked twice")
	}
	tool = ana.askTool("POST", c.one()+"/check", "", "200")
	if signInOfTool(tool) != "done" || tool.Problem != nil || tool.KeyAddedBy != "Ana" || levels(tool) != "close_error approval, list_errors allowed" {
		t.Errorf("%+v", tool)
	}

	// The access ends while an agent works. The call still arrives, and only once.
	c.bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(c.bo)
	c.opens(`"state":"ready"`)
	sign.Forget()
	c.calls(1, "list_errors", "did list_errors")
	if sign.Renewed() != 1 || strings.Count(strings.Join(ana.tool.Calls(), "\n"), "list_errors") != 2 { // the first one was refused
		t.Errorf("%d renewals, calls %q", sign.Renewed(), ana.tool.Calls())
	}

	// The service doesn't renew it any more.
	sign.Refuse = true
	sign.Forget()
	c.calls(2, "list_errors", "until an owner of the workspace puts it right")
	sent := len(ana.tool.Requests())
	c.calls(3, "list_errors", "until an owner of the workspace puts it right")
	if len(ana.tool.Requests()) != sent {
		t.Error("the tool was asked again")
	}
	list := ana.read("GET", c.acme+"/connected-tools", "")
	if !strings.Contains(list, `"signIn":"ended"`) || !strings.Contains(list, "Sign in again") {
		t.Error(list)
	}

	// Whoever signs in again goes on. Removing the tool also ends the access at the service.
	sign.Refuse = false
	_, _, again := ana.goes(ana.leaves(c.one()))
	c.calls(4, "list_errors", "did list_errors")
	kept := ana.text("SELECT string_agg(row_to_json(t)::text || encode(sealed_key, 'escape'), '') FROM connected_tools AS t")
	ana.expect("DELETE", c.one()+"?now=true", "", 204, "")
	soon(t, "the access still works at the service", func() bool { return len(sign.Ended()) >= 2 })
	for _, secret := range sign.Secrets() {
		if strings.Contains(log.String()+kept+list+reply+again, secret) {
			t.Errorf("%.12s… lies open", secret)
		}
	}
}

func TestOnlyWhoBeganASignInFinishesIt(t *testing.T) {
	t.Parallel()
	sign := &connectedtest.SignIn{}
	ana, bo, one := newSignInTool(t, sign)
	acme := one[:strings.Index(one, "/connected-tools")]
	page := `{"page":"` + ana.address + `"}`
	bo.expect("POST", one+"/sign-in", page, 403, `"owners_only"`)
	ana.expect("POST", one+"/sign-in", `{"page":"https://other.example.com"}`, 409, "if you open Workngn at "+ana.address)
	ana.expect("PATCH", acme+"/members/"+ana.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")
	elsewhere := "/api/v1/workspaces/" + bo.createWorkspace("Elsewhere") + one[strings.Index(one, "/connected-tools"):]
	bo.expect("POST", elsewhere+"/sign-in", page, 404, `"not_found"`)

	unfinished := func(name string, who *browser, change func(back string) string, want int, words string) {
		t.Helper()
		back := change(ana.leaves(one))
		status, to, body := who.goes(back)
		if status != want || !strings.Contains(to+body, words) {
			t.Errorf("%s: %s", name, body)
		}
		if n := ana.text("SELECT count(*)::text FROM connected_tools WHERE signs_in"); n != "0" {
			t.Fatalf("%s: signed in", name)
		}
	}
	same := func(back string) string { return back }
	with := func(name string, values ...string) func(string) string {
		return func(back string) string {
			address, _ := url.Parse(back)
			ask := address.Query()
			ask.Del(name)
			for _, value := range values {
				ask.Set(name, value)
			}
			address.RawQuery = ask.Encode()
			return address.String()
		}
	}
	unfinished("another owner", bo, same, 400, "isn&#39;t open any more")
	unfinished("another owner, in the same browser", bo, func(back string) string {
		address, _ := url.Parse(ana.address + "/api/v1/tool-sign-in")
		for _, cookie := range ana.client.Jar.Cookies(address) {
			if strings.HasPrefix(cookie.Name, "workngn_tool_sign_in_") {
				bo.client.Jar.SetCookies(address, []*http.Cookie{cookie})
			}
		}
		return back
	}, 400, "isn&#39;t open any more")
	unfinished("nobody", ana.another(), same, 401, "signed out")
	unfinished("another state", ana, with("state", "x"), 400, "isn&#39;t open any more")
	unfinished("another service", ana, with("iss", "https://other.example.com"), 303, "=failed.")
	unfinished("a service that doesn't say who it is", ana, with("iss"), 303, "=failed.")
	unfinished("a made up code", ana, with("code", "x"), 303, "=failed.")
	unfinished("the person says no", ana, func(back string) string { return with("error", "access_denied")(with("code")(back)) }, 303, "=refused.")
	unfinished("too late", ana, func(back string) string {
		ana.exec("UPDATE tool_sign_ins SET expires_at = now()")
		return back
	}, 400, "isn&#39;t open any more")
	unfinished("an older one", ana, func(back string) string {
		ana.leaves(one)
		return back
	}, 400, "isn&#39;t open any more")
	unfinished("the same person in another browser", ana, func(back string) string {
		address, _ := url.Parse(ana.address + "/api/v1/tool-sign-in")
		for _, cookie := range ana.client.Jar.Cookies(address) {
			if strings.HasPrefix(cookie.Name, "workngn_tool_sign_in_") {
				ana.client.Jar.SetCookies(address, []*http.Cookie{{Name: cookie.Name, Path: "/api/v1/tool-sign-in", MaxAge: -1}})
			}
		}
		return back
	}, 400, "isn&#39;t open any more")
	ended := len(sign.Ended())
	unfinished("someone entered a key meanwhile", ana, func(back string) string {
		bo.expect("PUT", one+"/key", `{"key":"`+toolSecret+`"}`, 200, "")
		return back
	}, 303, "=changed.")
	soon(t, "the unused access still works", func() bool { return len(sign.Ended()) == ended+2 })
	unfinished("not an owner any more", ana, func(back string) string {
		bo.expect("PATCH", acme+"/members/"+ana.members(acme)["Ana"].Id, `{"role":"member"}`, 200, "")
		return back
	}, 400, "isn&#39;t open any more")
	soon(t, "the unused access still works", func() bool { return len(sign.Ended()) == ended+4 })
}

// The service ends the whole sign-in if the same renewal comes twice.
func TestManyRenewalsAtOnce(t *testing.T) {
	t.Parallel()
	sign := &connectedtest.SignIn{Seconds: 30} // so it's already time to renew it
	ana, _, one := newSignInTool(t, sign)
	if status, to, body := ana.goes(ana.leaves(one)); status != 303 || !strings.Contains(to, "=done.") {
		t.Fatal(body)
	}
	sign.Seconds = 3600
	sign.Before = func(url.Values) { time.Sleep(300 * time.Millisecond) }
	parts := strings.Split(one, "/")
	refresh := func() {
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				if _, problem, err := ana.tools.Refresh(t.Context(), parts[4], parts[6]); err != nil || problem != connected.Works {
					t.Errorf("%q %v", problem, err)
				}
			})
		}
		all.Wait()
	}
	refresh()
	if sign.Renewed() != 1 {
		t.Errorf("%d renewals", sign.Renewed())
	}
	sign.Forget() // and all of them are refused at once
	refresh()
	if sign.Renewed() != 2 {
		t.Errorf("%d renewals", sign.Renewed())
	}
}

// Somebody registered Workngn at the service by hand. What they got for that goes only there.
func TestAServiceThatOnlyLetsInProgramsItKnows(t *testing.T) {
	log := captureLog(t) // for the whole program, so this test runs alone
	const secret = "program-recognizable-0123456789"
	sign := &connectedtest.SignIn{Secret: true}
	ana, _, one := newSignInTool(t, sign)
	sign.Only = &connectedtest.Registered{ID: "workngn-at-acme", Secret: secret, ReturnTo: ana.address + "/api/v1/tool-sign-in/callback"}
	all, service := one[:strings.LastIndex(one, "/")], "http://"+ana.tool.Address.String()
	asks := func(service, id, secret string) string {
		return `{"page":"` + ana.address + `","program":{"service":"` + service + `","id":"` + id + `","secret":"` + secret + `"}}`
	}
	page := `{"page":"` + ana.address + `"}`
	unknown := `"unknown":{"returnTo":"` + sign.Only.ReturnTo + `","service":"` + service + `"}`
	ana.expect("POST", one+"/sign-in", page, 200, unknown)

	// The person sees that the service is another one by now, also if this one would let us register.
	only := sign.Only
	sign.Only = nil
	ana.expect("POST", one+"/sign-in", asks("https://other.example.com", "x", secret), 200, unknown)
	sign.Only = only
	// It was entered for another service than the one that the tool names now.
	ana.expect("POST", one+"/sign-in", asks("https://other.example.com", "x", secret), 200, unknown)
	for _, wrong := range []string{asks(service, "", secret), asks(service, "x y", secret), asks(service, "x", "short")} {
		ana.expect("POST", one+"/sign-in", wrong, 400, "Check the client ID")
	}
	ana.expect("POST", one+"/sign-in", asks(service, "id-"+secret, secret), 400, "where people would see it")
	if n := ana.text("SELECT (SELECT count(*) FROM tool_sign_ins) + count(sealed_program) || '' FROM connected_tools"); n != "0" || strings.Contains(sign.Asked(), secret) {
		t.Fatalf("%s kept, or the secret left", n)
	}

	// A typing mistake, and then the right one. It's there for the next time, and only its ID can be seen.
	if _, to, body := ana.goes(ana.leavesWith(one, asks(service, "workngn-at-acme", secret+"x"))); !strings.Contains(to, "=failed.") {
		t.Fatal(body)
	}
	if _, to, body := ana.goes(ana.leavesWith(one, asks(service, "workngn-at-acme", secret))); !strings.Contains(to, "=done.") {
		t.Fatal(body)
	}
	sign.Forget()
	tool := ana.askTool("POST", one+"/check", "", "200") // renews with the secret
	if signInOfTool(tool) != "done" || tool.Problem != nil || sign.Renewed() != 1 || tool.Program == nil || tool.Program.Id != "workngn-at-acme" || tool.Program.Service != service {
		t.Errorf("%+v", tool)
	}
	if _, to, body := ana.goes(ana.leaves(one)); !strings.Contains(to, "=done.") {
		t.Fatal(body)
	}
	ana.tool.Offer(connectedtest.Action("list_errors", "Your secret is "+secret))
	if tool = ana.askTool("POST", one+"/check", "", "200"); tool.Problem == nil || !strings.Contains(*tool.Problem, "sent the key back") {
		t.Errorf("%+v", tool)
	}
	list := ana.read("GET", all, "")
	kept := ana.text("SELECT string_agg(row_to_json(t)::text || encode(sealed_program, 'escape'), '') FROM connected_tools AS t")
	if strings.Contains(list+kept+log.String(), secret) {
		t.Error("the secret lies open")
	}

	// The tool names another service later. That one gets nothing.
	sign.Change = func(path string, answer map[string]any) {
		if path == "/about" {
			answer["authorization_servers"] = []string{service + "/other"}
		}
	}
	asked := strings.Count(sign.Asked(), secret)
	sign.Serve = func(path string) (map[string]any, bool) {
		if path != "/.well-known/oauth-authorization-server/other" {
			return nil, false
		}
		return map[string]any{"issuer": service + "/other", "authorization_endpoint": service + "/authorize", "token_endpoint": service + "/token", "code_challenge_methods_supported": []string{"S256"}}, true
	}
	ana.expect("POST", one+"/sign-in", page, 200, `"service":"`+service+`/other"`)
	if strings.Count(sign.Asked(), secret) != asked {
		t.Error("the secret went to another service")
	}

	enterKey := func() { ana.askTool("PUT", one+"/key", `{"key":"`+toolSecret+`"}`, "200") }
	enterKey()
	if n := ana.text("SELECT count(sealed_program)::text FROM connected_tools"); n != "0" {
		t.Error("the secret is still there")
	}

	// Somebody enters a key while the server still asks the tool. The secret must not come after it.
	sign.Change = func(path string, _ map[string]any) {
		if path == "/about" {
			enterKey()
		}
	}
	ana.expect("POST", one+"/sign-in", asks(service, "workngn-at-acme", secret), 409, `"tool_changed"`)
	if n := ana.text("SELECT (SELECT count(*) FROM tool_sign_ins) + count(sealed_program) || '' FROM connected_tools"); n != "0" {
		t.Error("the secret was saved beside the key")
	}
}

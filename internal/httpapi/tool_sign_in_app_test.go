package httpapi

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"workbench/internal/connectedtest"
)

var appLink = regexp.MustCompile(`<a href="workngn://([^/"]+)(/w/[\w-]+/tools)#sign-in-app=([\w-]+)\.(\w+)">`)

// wordFrom comes back from the service in the person's own browser, which isn't signed in to Workngn. The word goes to
// the app on the same computer.
func (b *browser) wordFrom(back string) string {
	b.t.Helper()
	status, _, body := b.another().goes(back)
	found := appLink.FindStringSubmatch(body)
	if status != http.StatusOK || found == nil || "http://"+found[1] != b.address {
		b.t.Fatalf("%d %s", status, body)
	}
	return found[4]
}

func inApp(b *browser) string   { return `{"page":"` + b.address + `","app":"workngn"}` }
func wordOf(word string) string { return `{"word":"` + word + `"}` }

func TestSigningInAtAToolFromTheApp(t *testing.T) {
	log := captureLog(t) // for the whole program, so this test runs alone
	sign := &connectedtest.SignIn{}
	ana, _, one := newSignInTool(t, sign)
	back := ana.leavesWith(one, inApp(ana))
	word := ana.wordFrom(back)
	if tool := ana.text("SELECT signs_in::text FROM connected_tools"); tool != "false" {
		t.Fatal("the browser alone connected it")
	}
	if status, _, body := ana.another().goes(back); status != http.StatusBadRequest || strings.Contains(body, "workngn://") {
		t.Errorf("the address worked twice: %s", body)
	}
	kept := ana.text("SELECT row_to_json(s)::text || encode(answer, 'escape') FROM tool_sign_ins AS s")
	code := must(url.Parse(back)).Query().Get("code")
	if code == "" || strings.Contains(kept+log.String(), code) || strings.Contains(kept+log.String(), word) {
		t.Error("the code or the word lies open")
	}

	// Twice at once, only one counts.
	var all sync.WaitGroup
	replies := make([]string, 2)
	for i := range replies {
		all.Go(func() { replies[i] = ana.read("POST", one+"/sign-in/finish", wordOf(word)) })
	}
	all.Wait()
	if both := strings.Join(replies, "\n"); strings.Count(both, `"outcome":"done"`) != 1 || strings.Count(both, "409 ") != 1 {
		t.Fatal(both)
	}
	if tool := ana.askTool("POST", one+"/check", "", "200"); signInOfTool(tool) != "done" || tool.KeyAddedBy != "Ana" || tool.Problem != nil {
		t.Errorf("%+v", tool)
	}
}

func TestOnlyTheAppThatBeganASignInFinishesIt(t *testing.T) {
	t.Parallel()
	sign := &connectedtest.SignIn{}
	ana, bo, one := newSignInTool(t, sign)
	acme := one[:strings.Index(one, "/connected-tools")]
	finish := one + "/sign-in/finish"
	const gone = "isn't open any more"
	still := func(name string) {
		t.Helper()
		if n := ana.text("SELECT count(*)::text FROM connected_tools WHERE signs_in"); n != "0" {
			t.Fatalf("%s: signed in", name)
		}
	}
	// Another person's browser went there, and their app got the word.
	word := ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	bo.expect("POST", finish, wordOf(word), 403, `"owners_only"`)
	ana.expect("PATCH", acme+"/members/"+ana.members(acme)["Bo"].Id, `{"role":"owner"}`, 200, "")
	place := must(url.Parse(ana.address + one + "/sign-in"))
	give := func(to *browser) {
		for _, cookie := range ana.client.Jar.Cookies(place) {
			if cookie.Name == appCookie {
				to.client.Jar.SetCookies(place, []*http.Cookie{{Name: cookie.Name, Value: cookie.Value, Path: place.Path}})
			}
		}
	}
	give(bo) // even with the cookie of her app
	bo.expect("POST", finish, wordOf(word), 409, gone)
	ana.expect("POST", finish, wordOf(word), 409, gone)
	still("another owner")

	// Any website can open the app with a made up word. That ends nothing.
	word = ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	ana.expect("POST", finish, wordOf("x"), 409, gone)
	other := ana.askTool("POST", acme+"/connected-tools", `{"name":"Other","address":"`+ana.tool.URL()+`"}`, "201")
	ana.expect("POST", acme+"/connected-tools/"+other.Id+"/sign-in/finish", wordOf(word), 409, gone)
	still("a made up word")
	if n := ana.text("SELECT count(*)::text FROM tool_sign_ins"); n != "1" {
		t.Error("a wrong word ended the sign-in")
	}

	// The same person, but not the app that began it.
	ana.client.Jar.SetCookies(place, []*http.Cookie{{Name: appCookie, Path: place.Path, MaxAge: -1}})
	ana.expect("POST", finish, wordOf(word), 409, gone)
	still("another app of the same person")

	word = ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	ana.exec("UPDATE tool_sign_ins SET expires_at = now()")
	ana.expect("POST", finish, wordOf(word), 409, gone)
	back := ana.leavesWith(one, inApp(ana))
	ana.exec("UPDATE tool_sign_ins SET expires_at = now()")
	if status, _, body := ana.goes(back); status != http.StatusBadRequest {
		t.Errorf("too late in the browser: %s", body)
	}
	word = ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	ana.leaves(one) // begins again, in a browser
	ana.expect("POST", finish, wordOf(word), 409, gone)
	word = ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	next := ana.leavesWith(one, inApp(ana)) // begins again, in the same app
	ana.expect("POST", finish, wordOf(word), 409, gone)
	ana.wordFrom(next) // the new one is still open
	ana.expect("POST", one+"/sign-in", `{"page":"`+ana.address+`","app":"javascript"}`, 400, "")
	still("too late, or an older one")

	// What the service said counts as in a browser.
	for name, change := range map[string]func(url.Values){
		"refused": func(ask url.Values) { ask.Del("code"); ask.Set("error", "access_denied") },
		"failed":  func(ask url.Values) { ask.Set("iss", "https://other.example.com") },
	} {
		address := must(url.Parse(ana.leavesWith(one, inApp(ana))))
		ask := address.Query()
		change(ask)
		address.RawQuery = ask.Encode()
		ana.expect("POST", finish, wordOf(ana.wordFrom(address.String())), 200, `"outcome":"`+name+`"`)
		still(name)
	}
	word = ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	bo.expect("PUT", one+"/key", `{"key":"`+toolSecret+`"}`, 200, "")
	ana.expect("POST", finish, wordOf(word), 200, `"outcome":"changed"`)
	soon(t, "the unused access still works", func() bool { return len(sign.Ended()) == 2 })
	word = ana.wordFrom(ana.leavesWith(one, inApp(ana)))
	bo.expect("PATCH", acme+"/members/"+ana.members(acme)["Ana"].Id, `{"role":"member"}`, 200, "")
	ana.expect("POST", finish, wordOf(word), 403, `"owners_only"`)
	still("not an owner any more")
}

func must(address *url.URL, err error) *url.URL {
	if err != nil {
		panic(err)
	}
	return address
}

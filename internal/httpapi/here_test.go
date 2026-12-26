package httpapi

import (
	"testing"
	"time"

	"workbench/internal/accounts"
)

const (
	oneTimeSignIn = "/api/v1/one-time-sign-in"
	addPassword   = "/api/v1/me/password"
	noSuchAddress = `{"code":"not_found","message":"This address doesn't exist."}`
)

func startedByTheApp(t *testing.T) *browser {
	t.Helper()
	return newBrowserWithBeat(t, false, time.Second, func(s *server) {
		if state, err := s.accounts.StartHere(t.Context(), nil); err != nil || state != accounts.Nobody {
			t.Fatalf("%q %v", state, err)
		}
	})
}

func (b *browser) openInApp(name string) (code string) {
	b.t.Helper()
	code, err := b.people.SignInHere(b.t.Context(), name)
	if err != nil {
		b.t.Fatal(err)
	}
	b.expect("POST", oneTimeSignIn, `{"code":"`+code+`"}`, 200, `"email":""`)
	return code
}

func TestTheAppOpensAnAccountWithOnlyAName(t *testing.T) {
	t.Parallel()
	app := startedByTheApp(t)
	// Nobody can create the account by a request, not even on this computer.
	app.expect("GET", "/api/v1/me", "", 401, `"opens_in_app"`)
	app.expect("POST", "/api/v1/accounts", anaDetails, 403, `"wrong_setup_code"`)
	app.expect("POST", oneTimeSignIn, `{"code":""}`, 404, `"code_ended"`)
	app.expect("POST", oneTimeSignIn, `{"code":"","name":"Ana"}`, 400, "")

	code := app.openInApp("Ana")
	app.expect("GET", "/api/v1/me", "", 200, `"name":"Ana"`)
	app.expect("POST", "/api/v1/workspaces", `{"name":"Acme"}`, 201, "Acme")

	other := app.another()
	other.expect("POST", oneTimeSignIn, `{"code":"`+code+`"}`, 404, `"code_ended"`)
	other.expect("GET", "/api/v1/me", "", 401, `"opens_in_app"`)
	other.expect("GET", "/api/v1/workspaces", "", 401, `"not_signed_in"`)
	other.expect("POST", "/api/v1/session", `{"email":"","password":""}`, 401, `"wrong_credentials"`)
	other.expect("POST", addPassword, anaSignIn, 401, `"not_signed_in"`)

	app.expect("POST", addPassword, `{"email":"ana","password":"correct horse battery"}`, 400, "")
	app.expect("POST", addPassword, anaSignIn, 200, `"email":"ana@example.com"`)
	app.expect("POST", addPassword, anaSignIn, 409, `"has_password"`)
	app.expect("GET", "/api/v1/workspaces", "", 200, "Acme")
	app.expect("POST", "/api/v1/password-resets", `{"email":"ana@example.com"}`, 409, "In the menu of the Workngn app")
	other.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	other.expect("POST", "/api/v1/session", anaSignIn, 200, `"name":"Ana"`)
}

func TestAnOrdinaryServerHasNoSignInWithoutAPassword(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	browser.expect("GET", "/api/v1/me", "", 401, `"no_account_yet"`)
	for _, body := range []string{`{"code":"x"}`, `{"code":""}`, "no JSON"} {
		browser.expect("POST", oneTimeSignIn, body, 404, noSuchAddress)
	}
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	browser.expect("POST", oneTimeSignIn, `{"code":""}`, 404, noSuchAddress)
	browser.expect("POST", addPassword, anaSignIn, 404, noSuchAddress)
	browser.expect("DELETE", "/api/v1/session", "", 204, "")
	browser.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
}

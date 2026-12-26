package httpapi

import (
	"strings"
	"testing"
	"time"

	"workbench/internal/mailtest"
)

const (
	myPassword = "/api/v1/me/password"
	myEmail    = "/api/v1/me/email"
)

func TestBoChangesHowHeSignsIn(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcmeWith(t, time.Minute) // no beat could help
	computer := bo.connected(acme)
	phone := bo.another()
	phone.expect("POST", "/api/v1/session", boSignIn, 200, "")
	page, phones := bo.watch(acme, ""), phone.watch(acme, "")
	page.nextOfAnyKind()
	phones.nextOfAnyKind()

	// Nobody can do it without being signed in, or without the right password.
	stranger := bo.another()
	for path, body := range map[string]string{
		myPassword: `{"current":"correct horse battery","password":"a brand new password"}`,
		myEmail:    `{"current":"correct horse battery","email":"bo@example.org"}`,
	} {
		stranger.expect("PUT", path, body, 401, `"not_signed_in"`)
	}
	bo.expect("PUT", myPassword, `{"current":"wrong password","password":"a brand new password"}`, 403, `"wrong_credentials"`)
	bo.expect("PUT", myPassword, `{"current":"correct horse battery","password":"short"}`, 400, "at least 12")
	bo.expect("PUT", myEmail, `{"current":"wrong password","email":"ana@example.com"}`, 403, `"wrong_credentials"`)
	bo.expect("PUT", myEmail, `{"current":"correct horse battery","email":"ana@example.com"}`, 409, `{"code":"email_refused","message":"You can't use this email address here. Try another one."}`)

	bo.expect("PUT", myEmail, `{"current":"correct horse battery","email":"bo@example.org"}`, 200, `"email":"bo@example.org"`)
	phone.expect("GET", "/api/v1/me", "", 200, "bo@example.org") // still signed in

	bo.expect("PUT", myPassword, `{"current":"correct horse battery","password":"a brand new password"}`, 204, "")
	if code, _ := phones.untilClosed(); code != 4401 {
		t.Errorf("his phone was closed with %d, want 4401", code)
	}
	phone.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	bo.expect("GET", "/api/v1/me", "", 200, `"name":"Bo"`)
	phone.expect("POST", "/api/v1/session", `{"email":"bo@example.org","password":"a brand new password"}`, 200, "")

	// His computer goes on, and Ana notices nothing.
	computer.expect("GET", "/api/v1/runner/projects", "", 200, "")
	ana.expect("GET", "/api/v1/me", "", 200, "ana@example.com")
}

func TestBoConfirmsHisNewAddress(t *testing.T) {
	t.Parallel()
	ana, bo, _, _ := twoInAcme(t)
	mails := ana.setUpMail(&mailtest.Server{})
	const again, confirm = myEmail + "/waiting", myEmail + "/confirm"
	bo.expect("GET", myEmail, "", 200, `{"email":"bo@example.com"}`)
	bo.expect("POST", again, "", 404, `"not_found"`)

	// The answer is the same for Ana's address and for one that nobody has.
	for _, email := range []string{"ana@example.com", "bo@example.org"} {
		bo.expect("PUT", myEmail, `{"current":"correct horse battery","email":"`+email+`"}`, 202, `{"email":"`+email+`","expiresAt":"`)
		<-mails.Mails()
	}
	bo.expect("GET", myEmail, "", 200, `{"email":"bo@example.com","waiting":{"email":"bo@example.org"`)
	ana.expect("GET", myEmail, "", 200, `{"email":"ana@example.com"}`)
	bo.expect("POST", again, "", 202, `"email":"bo@example.org"`)
	_, code, _ := strings.Cut((<-mails.Mails()).Text, "https://chat.example.com/confirm-email#")
	code, _, _ = strings.Cut(strings.ReplaceAll(code, "\r", ""), "\n")
	use := `{"code":"` + code + `"}`

	bo.another().expect("POST", confirm, use, 401, `"not_signed_in"`)
	bo.another().expect("GET", myEmail, "", 401, `"not_signed_in"`)
	bo.another().expect("POST", again, "", 401, `"not_signed_in"`)
	bo.another().expect("DELETE", again, "", 401, `"not_signed_in"`)
	ana.expect("POST", confirm, use, 404, `"email_link_ended"`)
	bo.expect("POST", confirm, use, 200, `"email":"bo@example.org"`)
	bo.expect("POST", confirm, use, 404, `"email_link_ended"`)
	if last := <-mails.Mails(); last.To != "bo@example.com" {
		t.Errorf("the last email went to %s", last.To)
	}

	bo.expect("PUT", myEmail, `{"current":"correct horse battery","email":"bobby@example.org"}`, 202, "")
	bo.expect("DELETE", again, "", 204, "")
	bo.expect("GET", myEmail, "", 200, `{"email":"bo@example.org"}`)
}

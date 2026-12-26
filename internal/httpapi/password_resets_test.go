package httpapi

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/config"
	"workbench/internal/mail"
	"workbench/internal/mailtest"
)

const (
	askForAna    = `{"email":"ana@example.com"}`
	askForNobody = `{"email":"nobody@example.com"}`
)

func TestPasswordResetJourney(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	mails := browser.setUpMail(&mailtest.Server{})

	// Someone else asks for Ana, and pretends that the server has another name.
	request, err := http.NewRequestWithContext(t.Context(), "POST", browser.address+"/api/v1/password-resets", strings.NewReader(askForAna))
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "evil.example"
	request.Header.Set("X-Forwarded-Host", "evil.example")
	reply, err := testClient(t, nil).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	reply.Body.Close()
	if reply.StatusCode != 202 {
		t.Fatalf("status %d", reply.StatusCode)
	}
	email := <-mails.Mails()
	_, code, found := strings.Cut(email.Text, "https://chat.example.com/reset-password#")
	if !found || strings.Contains(email.Text, "evil") {
		t.Fatalf("wrong link in %q", email.Text)
	}
	code, _, _ = strings.Cut(code, "\n")

	use := func(password string) string { return fmt.Sprintf(`{"code":%q,"password":%q}`, code, password) }
	browser.expect("POST", "/api/v1/password-resets/use", use("short"), 400, `"invalid_request"`)
	browser.expect("GET", "/api/v1/me", "", 200, "")
	browser.expect("POST", "/api/v1/password-resets/use", use("a brand new password"), 204, "")
	browser.expect("GET", "/api/v1/me", "", 401, `"not_signed_in"`)
	browser.expect("POST", "/api/v1/password-resets/use", use("another new password"), 404, `"reset_link_ended"`)
	browser.expect("POST", "/api/v1/session", anaSignIn, 401, `"wrong_credentials"`)
	browser.expect("POST", "/api/v1/session", `{"email":"ana@example.com","password":"a brand new password"}`, 200, `"name":"Ana"`)
}

// Nothing can read the accounts here. Both replies still come, so neither can depend on whether
// there is an account.
func TestAskingForALinkDoesNotShowWhoHasAnAccount(t *testing.T) {
	t.Parallel()
	browser, pool := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	mails := browser.setUpMail(&mailtest.Server{})
	lock, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(t.Context())
	if _, err := lock.Exec(t.Context(), "LOCK TABLE users IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	ask := func(email string) (all string) {
		client := testClient(t, nil)
		client.Timeout = 5 * time.Second
		reply, err := client.Post(browser.address+"/api/v1/password-resets", "application/json", strings.NewReader(email))
		if err != nil {
			t.Fatalf("the answer waits for the account: %v", err)
		}
		defer reply.Body.Close()
		body, _ := io.ReadAll(reply.Body)
		headers := maps.Clone(reply.Header)
		headers.Del("Date")
		return fmt.Sprint(reply.StatusCode, headers, string(body))
	}
	if ana, nobody := ask(askForAna), ask(askForNobody); ana != nobody || !strings.HasPrefix(ana, "202 ") {
		t.Errorf("for Ana %q, for nobody %q", ana, nobody)
	}
	lock.Rollback(t.Context())
	if err := browser.people.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(mails.Mails()); n != 1 {
		t.Errorf("%d emails, want 1", n)
	}
	for range 4 {
		browser.expect("POST", "/api/v1/password-resets", askForNobody, 202, "")
	}
	if reply := browser.expect("POST", "/api/v1/password-resets", askForNobody, 429, `"too_many_attempts"`); reply.Header.Get("Retry-After") == "" {
		t.Error("it doesn't say how long to wait")
	}
}

func TestWithoutMailPeopleAreSentToTheAdministrator(t *testing.T) {
	t.Parallel()
	browser, _ := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	for _, body := range []string{askForAna, askForNobody} {
		browser.expect("POST", "/api/v1/password-resets", body, 409, `{"code":"mail_not_set_up","message":"This server can't send email. Whoever runs it can make a link for you with the command reset-link."}`)
	}
}

func TestAResetEndsLiveConnections(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	anas, bos := ana.watch(acme, ""), bo.watch(acme, "")
	anas.next()
	bos.next()
	_, code, err := ana.people.CreateReset(t.Context(), "bo@example.com")
	if err != nil {
		t.Fatal(err)
	}
	ana.expect("POST", "/api/v1/password-resets/use", `{"code":"`+code+`","password":"a brand new password"}`, 204, "")
	start := time.Now()
	if code, _ := bos.untilClosed(); code != 4401 {
		t.Errorf("closed with %d, want 4401", code)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("it took %v, so the connection wasn't told at once", took)
	}
	ana.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	if got := anas.next(); describe(got) != "message_sent 1 Hi" {
		t.Errorf("someone else's connection got %q", describe(got))
	}
}

// The fake refuses the email and repeats its link, as some spam filters do.
func TestAResetCodeNeverReachesTheLog(t *testing.T) {
	browser, _ := newBrowser(t)
	browser.expect("POST", "/api/v1/accounts", anaDetails, 201, "")
	browser.setUpMail(&mailtest.Server{Refuse: map[string]string{"text": "554 spam:"}})
	log := captureLog(t)
	browser.expect("POST", "/api/v1/password-resets", askForAna, 202, "")
	if err := browser.people.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "554") || strings.Contains(log.String(), accounts.ResetLink("", "")) || strings.Contains(log.String(), "ana@") {
		t.Errorf("log %q", log)
	}
}

func (b *browser) setUpMail(server *mailtest.Server) *mailtest.Server {
	b.t.Helper()
	server.Start(b.t)
	b.people.SetUpMail(mail.New(config.Mail{Server: server.Address, From: "workbench@example.com"}), "https://chat.example.com")
	return server
}

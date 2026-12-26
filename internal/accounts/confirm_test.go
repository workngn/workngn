package accounts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/mail"
)

const newAddress = "ana@example.org"

// askFor asks for a new address and returns the code in the email that comes there.
func askFor(t *testing.T, service *Service, mails outbox, session, email string) (code string) {
	t.Helper()
	if account, waiting, err := service.ChangeEmail(t.Context(), session, goodPassword, email); err != nil || waiting == nil || waiting.Email != email || account.Email != "ana@example.com" {
		t.Fatalf("%+v %+v %v", account, waiting, err)
	}
	return emailCode(t, mails, email)
}

func emailCode(t *testing.T, mails outbox, to string) string {
	t.Helper()
	sent := <-mails
	_, code, found := strings.Cut(sent.text, "https://chat.example.com/confirm-email#")
	if !found || sent.to != to || strings.Contains(sent.text, "ana@example.com") {
		t.Fatalf("%+v", sent)
	}
	code, _, _ = strings.Cut(code, "\n")
	return code
}

func expectLinkEnded(t *testing.T, service *Service, name, session, code string) {
	t.Helper()
	if _, err := service.ConfirmEmail(t.Context(), session, code); !errors.Is(err, ErrEmailLinkEnded) {
		t.Errorf("%s: err=%v, want ErrEmailLinkEnded", name, err)
	}
}

func TestANewAddressCountsOnlyAfterItsLink(t *testing.T) {
	t.Parallel()
	service, pool, laptop, phone := anaTwice(t)
	mails := setUpMail(service)
	_, bo, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	reset := createReset(t, service, "ana@example.com")
	if _, _, err := service.ChangeEmail(t.Context(), laptop, "wrong password", newAddress); !errors.Is(err, ErrWrongPassword) {
		t.Error(err)
	}
	code := askFor(t, service, mails, laptop, newAddress)
	var stored string
	if err := pool.QueryRow(t.Context(), "SELECT r::text || encode(code_hash, 'escape') FROM email_changes AS r").Scan(&stored); err != nil || strings.Contains(stored, code) {
		t.Fatalf("the secret code itself is stored: %q %v", stored, err)
	}

	// Until then nothing changes, and whoever reads that mailbox can't use the link for themselves.
	if _, _, err := service.SignIn(t.Context(), newAddress, goodPassword, "10.0.0.1"); !errors.Is(err, ErrWrongCredentials) {
		t.Errorf("signing in with the new address: %v", err)
	}
	expectLinkEnded(t, service, "Bo", bo, code)
	expectLinkEnded(t, service, "made up", laptop, "made up")
	if _, err := service.ConfirmEmail(t.Context(), "nobody", code); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("nobody: %v", err)
	}
	if now, _, err := service.SignedIn(t.Context(), laptop); err != nil || now.Email != "ana@example.com" {
		t.Fatalf("%+v %v", now, err)
	}

	// Her phone opens the email.
	if now, err := service.ConfirmEmail(t.Context(), phone, code); err != nil || now.Email != newAddress {
		t.Fatalf("%+v %v", now, err)
	}
	expectLinkEnded(t, service, "a second time", phone, code)
	if sent := <-mails; sent.to != "ana@example.com" || strings.Contains(sent.text, "example.org") {
		t.Errorf("the old address got %+v", sent)
	}
	if now, _, err := service.SignedIn(t.Context(), laptop); err != nil || now.Email != newAddress {
		t.Errorf("%+v %v", now, err)
	}
	if err := service.ResetPassword(t.Context(), reset, newPassword); !errors.Is(err, ErrResetLinkEnded) {
		t.Errorf("the reset link that went to the old address: %v", err)
	}
	if waiting, err := service.EmailWaiting(t.Context(), mustID(t, service, laptop)); err != nil || waiting != nil {
		t.Errorf("%+v still waits (%v)", waiting, err)
	}
	// Writing it in another way needs no link.
	if saved, waiting, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "Ana@example.org"); err != nil || waiting != nil || saved.Email != "Ana@example.org" {
		t.Errorf("%+v %+v %v", saved, waiting, err)
	}
}

func mustID(t *testing.T, service *Service, session string) string {
	t.Helper()
	account, _, err := service.SignedIn(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	return account.ID
}

func TestWhatEndsALinkForANewAddress(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*testing.T, *Service, outbox, string) error{
		"another address": func(t *testing.T, s *Service, mails outbox, session string) error {
			askFor(t, s, mails, session, "other@example.org")
			return nil
		},
		"a newer link": func(t *testing.T, s *Service, mails outbox, session string) error {
			_, err := s.SendEmailLinkAgain(t.Context(), session)
			return err
		},
		"giving it up": func(t *testing.T, s *Service, _ outbox, session string) error {
			return s.GiveUpEmail(t.Context(), session)
		},
		"a new password": func(t *testing.T, s *Service, _ outbox, session string) error {
			return s.ChangePassword(t.Context(), session, goodPassword, newPassword)
		},
		"an hour": func(t *testing.T, s *Service, _ outbox, _ string) error {
			_, err := s.db.Exec(t.Context(), "UPDATE email_changes SET expires_at = expires_at - interval '1 hour'")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, _, laptop, _ := anaTwice(t)
			mails := setUpMail(service)
			code := askFor(t, service, mails, laptop, newAddress)
			if err := end(t, service, mails, laptop); err != nil {
				t.Fatal(err)
			}
			expectLinkEnded(t, service, name, laptop, code)
			if now, _, err := service.SignedIn(t.Context(), laptop); err != nil || now.Email != "ana@example.com" {
				t.Errorf("%+v %v", now, err)
			}
		})
	}
}

// After these two, she isn't signed in any more. So this looks at what is stored.
func TestAResetAndADeletionForgetTheNewAddress(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*testing.T, *Service, string) error{
		"reset": func(t *testing.T, s *Service, _ string) error {
			return s.ResetPassword(t.Context(), createReset(t, s, "ana@example.com"), newPassword)
		},
		"deletion": func(t *testing.T, s *Service, session string) error {
			return pgx.BeginFunc(t.Context(), s.db, func(tx pgx.Tx) error {
				_, err := StartDeleting(t.Context(), tx, session, "", true)
				return err
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, pool, laptop, _ := anaTwice(t)
			askFor(t, service, setUpMail(service), laptop, newAddress)
			if err := end(t, service, laptop); err != nil {
				t.Fatal(err)
			}
			var links, attempts int
			if err := pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM email_changes), (SELECT count(*) FROM sign_in_attempts WHERE key LIKE '%example.org')").Scan(&links, &attempts); err != nil || links != 0 || attempts != 0 {
				t.Errorf("%d links and %d attempts still have the new address (%v)", links, attempts, err)
			}
		})
	}
}

// Asking gives no hint. Only whoever reads Bo's mailbox and opens the link hears that he has an account.
func TestATakenAddressShowsOnlyBehindItsLink(t *testing.T) {
	t.Parallel()
	service, _, laptop, _ := anaTwice(t)
	mails := setUpMail(service)
	if _, _, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword); err != nil {
		t.Fatal(err)
	}
	code := askFor(t, service, mails, laptop, "bo@example.com")
	if _, err := service.ConfirmEmail(t.Context(), laptop, code); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("err=%v, want ErrEmailTaken", err)
	}
	if now, _, err := service.SignedIn(t.Context(), laptop); err != nil || now.Email != "ana@example.com" {
		t.Errorf("%+v %v", now, err)
	}
	waitSoon(t, service)
	if len(mails) != 0 {
		t.Errorf("a refusal sent %+v", <-mails)
	}
}

func TestNobodyCanFillAStrangersInbox(t *testing.T) {
	t.Parallel()
	service, _, laptop, _ := anaTwice(t)
	mails := setUpMail(service)
	_, bo, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	// One account, also when it asks for the same link again.
	askFor(t, service, mails, laptop, "stranger@example.org")
	for range freeForEmail - 1 {
		if _, err := service.SendEmailLinkAgain(t.Context(), laptop); err != nil {
			t.Fatal(err)
		}
	}
	_, err = service.SendEmailLinkAgain(t.Context(), laptop)
	waitOf(t, err)
	_, _, err = service.ChangeEmail(t.Context(), laptop, goodPassword, "somebody@example.org")
	waitOf(t, err)
	// Another account finds the same address used up, however it's written, and no other one.
	_, _, err = service.ChangeEmail(t.Context(), bo, goodPassword, "Stranger@example.org")
	waitOf(t, err)
	if _, waiting, err := service.ChangeEmail(t.Context(), bo, goodPassword, "bo@example.org"); err != nil || waiting == nil {
		t.Errorf("%+v %v", waiting, err)
	}
}

// The limits count for the address, whoever has the account.
func TestANewAccountDoesntStartTheEmailsAgain(t *testing.T) {
	t.Parallel()
	service, pool, laptop, _ := anaTwice(t)
	mails := setUpMail(service)
	const stranger = "stranger@example.org"
	for range freeForEmail {
		askFor(t, service, mails, laptop, stranger)
		if err := service.RequestReset(t.Context(), "ana@example.com", "10.0.0.1"); err != nil {
			t.Fatal(err)
		}
		waitSoon(t, service)
		<-mails
	}
	if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		leaver, err := StartDeleting(t.Context(), tx, laptop, "", true)
		if err != nil {
			return err
		}
		return FinishDeleting(t.Context(), tx, leaver.ID)
	}); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM sign_in_attempts WHERE key LIKE '%example%'").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d attempts still name an address (%v)", left, err)
	}
	_, again, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = service.ChangeEmail(t.Context(), again, goodPassword, "Stranger@example.org")
	waitOf(t, err)
	waitOf(t, service.RequestReset(t.Context(), "Ana@example.com", "10.0.0.2"))
	waitSoon(t, service)
	if len(mails) != 0 {
		t.Errorf("one more was sent: %+v", <-mails)
	}
}

func TestSendingAgainNeedsAWaitingAddress(t *testing.T) {
	t.Parallel()
	service, _, laptop, phone := anaTwice(t)
	mails := setUpMail(service)
	if _, err := service.SendEmailLinkAgain(t.Context(), laptop); !errors.Is(err, ErrNothingWaits) {
		t.Error(err)
	}
	askFor(t, service, mails, laptop, newAddress)
	if waiting, err := service.SendEmailLinkAgain(t.Context(), phone); err != nil || waiting.Email != newAddress {
		t.Fatalf("%+v %v", waiting, err)
	}
	if _, err := service.ConfirmEmail(t.Context(), laptop, emailCode(t, mails, newAddress)); err != nil {
		t.Errorf("the second link: %v", err)
	}
}

// The mail server is away for a moment. Meanwhile she gives up, so nothing may come any more.
func TestAGivenUpAddressGetsNoLateEmail(t *testing.T) {
	t.Parallel()
	service, _, laptop, _ := anaTwice(t)
	tries, goOn := make(chan string, 9), make(chan struct{})
	service.SetUpMail(sendFunc(func(_ context.Context, to, _ string) error {
		tries <- to
		<-goOn
		return mail.ErrTemporary
	}), "https://chat.example.com")
	service.mailPauses = service.mailPauses[:1]
	service.mailPauses[0] = 0
	if _, _, err := service.ChangeEmail(t.Context(), laptop, goodPassword, newAddress); err != nil {
		t.Fatal(err)
	}
	<-tries
	if err := service.GiveUpEmail(t.Context(), laptop); err != nil {
		t.Fatal(err)
	}
	close(goOn)
	waitSoon(t, service)
	if len(tries) != 0 {
		t.Error("it was sent again")
	}
}

// Two devices press the button at the same moment, or one presses it while the other changes the password.
func TestALinkAndAnotherChangeAtTheSameMoment(t *testing.T) {
	t.Parallel()
	service, pool, laptop, phone := anaTwice(t)
	mails := setUpMail(service)
	code := askFor(t, service, mails, laptop, newAddress)
	results := make(chan error, 2)
	for _, session := range []string{laptop, phone} {
		go func() {
			_, err := service.ConfirmEmail(t.Context(), session, code)
			results <- err
		}()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrEmailLinkEnded) {
		t.Errorf("%v and %v", first, second)
	}
	<-mails // to the old address

	// The new password is almost saved. The link must not work after it.
	if _, _, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "third@example.org"); err != nil {
		t.Fatal(err)
	}
	code = emailCode(t, mails, "third@example.org")
	change, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(t.Context())
	if _, err := change.Exec(t.Context(), "UPDATE users SET password_hash = 'x' WHERE name = 'Ana'"); err != nil {
		t.Fatal(err)
	}
	go func() {
		_, err := service.ConfirmEmail(t.Context(), laptop, code)
		results <- err
	}()
	waitUntilBlocked(t, pool, results)
	// Whoever confirms waits for the person before it touches the link. Otherwise both would wait for each other here.
	if _, err := change.Exec(t.Context(), "DELETE FROM email_changes"); err != nil {
		t.Fatal(err)
	}
	if err := change.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-results; !errors.Is(err, ErrEmailLinkEnded) {
		t.Errorf("err=%v, want ErrEmailLinkEnded", err)
	}
}

// She asks with the old password while a new one is being saved on another device.
func TestNoLinkAfterThePasswordChanged(t *testing.T) {
	t.Parallel()
	service, pool, laptop, _ := anaTwice(t)
	mails := setUpMail(service)
	change, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(t.Context())
	if _, err := change.Exec(t.Context(), "UPDATE users SET password_hash = $1", hashPassword(newPassword)); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, _, err := service.ChangeEmail(t.Context(), laptop, goodPassword, newAddress)
		result <- err
	}()
	waitUntilBlocked(t, pool, result)
	if err := change.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrWrongPassword) {
		t.Errorf("err=%v, want ErrWrongPassword", err)
	}
	waitSoon(t, service)
	if len(mails) != 0 {
		t.Errorf("it sent %+v", <-mails)
	}
}

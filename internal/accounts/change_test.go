package accounts

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// anaTwice is Ana, signed in on two devices.
func anaTwice(t *testing.T) (service *Service, pool *pgxpool.Pool, laptop, phone string) {
	t.Helper()
	service, pool = newService(t, true)
	signUp(t, service)
	codes := make([]string, 2)
	for i := range codes {
		var err error
		if _, codes[i], err = service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	return service, pool, codes[0], codes[1]
}

func TestANewPasswordSignsOutTheOthers(t *testing.T) {
	t.Parallel()
	service, _, laptop, phone := anaTwice(t)
	_, bo, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	link := createReset(t, service, "ana@example.com")

	for name, try := range map[string]struct {
		session, current, next string
		want                   error
	}{
		"wrong password": {laptop, "wrong password", newPassword, ErrWrongPassword},
		"none":           {laptop, "", newPassword, ErrWrongPassword},
		"nobody":         {"made up", goodPassword, newPassword, ErrNotSignedIn},
	} {
		if err := service.ChangePassword(t.Context(), try.session, try.current, try.next); !errors.Is(err, try.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []string{"12345678901", strings.Repeat("a", 1025)} {
		if err := service.ChangePassword(t.Context(), laptop, goodPassword, bad); !errors.As(err, &InvalidError{}) {
			t.Errorf("%d characters: %v", len(bad), err)
		}
	}
	if _, _, err := service.SignedIn(t.Context(), phone); err != nil {
		t.Fatalf("a refusal signed out her phone: %v", err)
	}

	if err := service.ChangePassword(t.Context(), laptop, goodPassword, newPassword); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{laptop, bo} {
		if _, _, err := service.SignedIn(t.Context(), code); err != nil {
			t.Errorf("it signed out too much: %v", err)
		}
	}
	if _, _, err := service.SignedIn(t.Context(), phone); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("her phone: %v", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1"); !errors.Is(err, ErrWrongCredentials) {
		t.Errorf("the old password: %v", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", newPassword, "10.0.0.1"); err != nil {
		t.Errorf("the new password: %v", err)
	}
	if err := service.ResetPassword(t.Context(), link, "yet another password"); !errors.Is(err, ErrResetLinkEnded) {
		t.Errorf("the open link: %v", err)
	}
}

func TestANewEmailAddress(t *testing.T) {
	t.Parallel()
	service, _, laptop, phone := anaTwice(t)
	mails := setUpMail(service)
	if _, _, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword); err != nil {
		t.Fatal(err)
	}
	link := createReset(t, service, "ana@example.com")

	for name, try := range map[string]struct {
		session, current, email string
		want                    error
	}{
		"wrong password":       {laptop, "wrong password", "ana@example.org", ErrWrongPassword},
		"wrong, and it's Bo's": {laptop, "wrong password", "bo@example.com", ErrWrongPassword},
		"nobody":               {"made up", goodPassword, "ana@example.org", ErrNotSignedIn},
		"Bo's":                 {laptop, goodPassword, " BO@example.com", ErrEmailRefused},
	} {
		if _, err := service.ChangeEmail(t.Context(), try.session, try.current, try.email); !errors.Is(err, try.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "ana"); !errors.As(err, &InvalidError{}) {
		t.Errorf("no address: %v", err)
	}
	waitSoon(t, service)
	if len(mails) != 0 {
		t.Errorf("a refusal sent %q", <-mails)
	}

	// Another way to write the same address is no news for anybody.
	if saved, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "Ana@example.com"); err != nil || saved.Email != "Ana@example.com" {
		t.Fatalf("%+v %v", saved, err)
	}
	if saved, err := service.ChangeEmail(t.Context(), laptop, goodPassword, " ana@example.org "); err != nil || saved.Email != "ana@example.org" {
		t.Fatalf("%+v %v", saved, err)
	}
	waitSoon(t, service)
	if len(mails) != 1 {
		t.Fatalf("%d emails", len(mails))
	}
	if sent := <-mails; sent.to != "Ana@example.com" || strings.Contains(sent.text, "example.org") || !strings.Contains(sent.text, "https://chat.example.com") {
		t.Errorf("%+v", sent)
	}
	for _, code := range []string{laptop, phone} {
		if now, _, err := service.SignedIn(t.Context(), code); err != nil || now.Email != "ana@example.org" {
			t.Errorf("%+v %v", now, err)
		}
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1"); !errors.Is(err, ErrWrongCredentials) {
		t.Errorf("the old address: %v", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.org", goodPassword, "10.0.0.1"); err != nil {
		t.Errorf("the new address: %v", err)
	}
	if err := service.ResetPassword(t.Context(), link, newPassword); !errors.Is(err, ErrResetLinkEnded) {
		t.Errorf("the link that went to the old address: %v", err)
	}
	if _, _, err := service.SignUp(t.Context(), "Cem", "ana@example.com", goodPassword); err != nil {
		t.Errorf("the old address isn't free: %v", err)
	}
}

func TestChangingIsSlowedDown(t *testing.T) {
	t.Parallel()
	service, _, laptop, _ := anaTwice(t)
	if _, _, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword); err != nil {
		t.Fatal(err)
	}
	// With the right password, she can't try a long list of addresses either.
	for range freeForEmail {
		if _, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "bo@example.com"); !errors.Is(err, ErrEmailRefused) {
			t.Fatal(err)
		}
	}
	_, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "ana@example.org")
	waitOf(t, err)

	// Wrong passwords count together for both changes, and never against signing in.
	for i := range freeForEmail {
		if i%2 == 0 {
			_, err = service.ChangeEmail(t.Context(), laptop, "wrong password", "ana@example.org")
		} else {
			err = service.ChangePassword(t.Context(), laptop, "wrong password", newPassword)
		}
		if !errors.Is(err, ErrWrongPassword) {
			t.Fatal(err)
		}
	}
	waitOf(t, service.ChangePassword(t.Context(), laptop, goodPassword, newPassword))
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.2"); err != nil {
		t.Errorf("signing in: %v", err)
	}
}

func TestOnlyANameHasNothingToChange(t *testing.T) {
	t.Parallel()
	service, _ := startHere(t)
	_, session := signInHere(t, service, "Ana")
	if err := service.ChangePassword(t.Context(), session, "", newPassword); !errors.Is(err, ErrNoPassword) {
		t.Error(err)
	}
	if _, err := service.ChangeEmail(t.Context(), session, "", "ana@example.com"); !errors.Is(err, ErrNoPassword) {
		t.Error(err)
	}
}

// Whoever knows the password changes it on two devices at once. One of them wins, and signs out the other.
func TestTwoNewPasswordsAtTheSameMoment(t *testing.T) {
	t.Parallel()
	service, _, laptop, phone := anaTwice(t)
	type try struct {
		session, password string
		err               error
	}
	results := make(chan try, 2)
	for i, session := range []string{laptop, phone} {
		go func() {
			password := fmt.Sprintf("a brand new password %d", i)
			results <- try{session, password, service.ChangePassword(t.Context(), session, goodPassword, password)}
		}()
	}
	won, lost := <-results, <-results
	if won.err != nil {
		won, lost = lost, won
	}
	// The slower one can also start only after the other is done.
	if won.err != nil || !errors.Is(lost.err, ErrNotSignedIn) && !errors.Is(lost.err, ErrWrongPassword) {
		t.Fatalf("%v and %v", won.err, lost.err)
	}
	if _, _, err := service.SignedIn(t.Context(), won.session); err != nil {
		t.Error(err)
	}
	if _, _, err := service.SignedIn(t.Context(), lost.session); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("the other device: %v", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", won.password, "10.0.0.1"); err != nil {
		t.Error(err)
	}
}

// Two tabs of one browser share the sign-in, so only the old password tells that the other tab was faster.
func TestTwoTabsChangeThePasswordAtTheSameMoment(t *testing.T) {
	t.Parallel()
	service, pool, laptop, _ := anaTwice(t)
	first, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(t.Context())
	if _, err := first.Exec(t.Context(), "UPDATE users SET password_hash = $1", hashPassword(newPassword)); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		result <- service.ChangePassword(t.Context(), laptop, goodPassword, "yet another password")
	}()
	waitUntilBlocked(t, pool, result)
	if err := first.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrWrongPassword) {
		t.Errorf("err=%v, want ErrWrongPassword", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", newPassword, "10.0.0.1"); err != nil {
		t.Errorf("the faster one doesn't count: %v", err)
	}
}

// Somebody who still reads the old mailbox asks for a link just while the address changes.
func TestNoLinkForAnAddressThatIsChanging(t *testing.T) {
	t.Parallel()
	service, pool, _, _ := anaTwice(t)
	change, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer change.Rollback(t.Context())
	if _, err := change.Exec(t.Context(), "UPDATE users SET email = 'ana@example.org'"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, _, err := service.CreateReset(t.Context(), "ana@example.com")
		result <- err
	}()
	waitUntilBlocked(t, pool, result)
	if err := change.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrNoAccount) {
		t.Errorf("err=%v, want ErrNoAccount", err)
	}
	var links int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM password_resets").Scan(&links); err != nil || links != 0 {
		t.Errorf("%d links (%v)", links, err)
	}
}

// The other way round: the link is almost saved when the address changes.
func TestAChangeEndsALinkThatIsBeingSaved(t *testing.T) {
	t.Parallel()
	service, pool, laptop, _ := anaTwice(t)
	link, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer link.Rollback(t.Context())
	for _, sql := range []string{
		"INSERT INTO password_resets (user_id, code_hash, expires_at) SELECT id, 'x', now() + interval '1 hour' FROM users",
		"SELECT 1 FROM users FOR KEY SHARE",
	} {
		if _, err := link.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	result := make(chan error, 1)
	go func() {
		_, err := service.ChangeEmail(t.Context(), laptop, goodPassword, "ana@example.org")
		result <- err
	}()
	waitUntilBlocked(t, pool, result)
	if err := link.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	var links int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM password_resets").Scan(&links); err != nil || links != 0 {
		t.Errorf("%d links still work (%v)", links, err)
	}
}

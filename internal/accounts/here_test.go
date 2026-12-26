package accounts

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// startHere is a server that the app started, on a database where nobody has an account.
func startHere(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	service, pool := newService(t, false)
	if state, err := service.StartHere(t.Context(), nil); err != nil || state != Nobody {
		t.Fatalf("%q %v", state, err)
	}
	return service, pool
}

func signInHere(t *testing.T, service *Service, name string) (Account, string) {
	t.Helper()
	code, err := service.SignInHere(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	account, session, err := service.UseOneTimeCode(t.Context(), code)
	if err != nil {
		t.Fatal(err)
	}
	return account, session
}

func TestANameIsEnoughOnOnesOwnComputer(t *testing.T) {
	t.Parallel()
	service, pool := startHere(t)
	for _, name := range []string{"", "  ", "\u200b", "a\nb"} {
		if _, err := service.SignInHere(t.Context(), name); !errors.As(err, &InvalidError{}) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	ana, session := signInHere(t, service, " Ana ")
	if ana.Name != "Ana" || ana.Email != "" {
		t.Fatalf("%+v", ana)
	}
	if now, _, err := service.SignedIn(t.Context(), session); err != nil || now != ana {
		t.Fatalf("%+v %v", now, err)
	}

	// The sign-in got lost. The name doesn't matter any more.
	if again, _ := signInHere(t, service, "Bo"); again != ana {
		t.Fatalf("a second account: %+v", again)
	}

	// The app starts the server again: whoever has an old sign-in can't use it.
	next := New(pool, false)
	if state, err := next.StartHere(t.Context(), nil); err != nil || state != OnlyName {
		t.Fatalf("%q %v", state, err)
	}
	if _, _, err := next.SignedIn(t.Context(), session); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("an old sign-in still works: %v", err)
	}
	if again, _ := signInHere(t, next, ""); again != ana {
		t.Errorf("%+v", again)
	}
}

func TestAOneTimeCodeWorksOnce(t *testing.T) {
	t.Parallel()
	service, _ := startHere(t)
	ended := func(what, code string) {
		t.Helper()
		if _, _, err := service.UseOneTimeCode(t.Context(), code); !errors.Is(err, ErrOneTimeCodeEnded) {
			t.Errorf("%s: %v", what, err)
		}
	}
	ended("before there is one", "")
	older, err := service.SignInHere(t.Context(), "Ana")
	if err != nil {
		t.Fatal(err)
	}
	code, err := service.SignInHere(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	ended("the one before", older)
	ended("no code", "")

	// Wrong codes didn't end it. Of many who use it at the same moment, one gets in.
	var wait sync.WaitGroup
	var in int
	var mu sync.Mutex
	for range 8 {
		wait.Go(func() {
			_, _, err := service.UseOneTimeCode(t.Context(), code)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				in++
			} else if !errors.Is(err, ErrOneTimeCodeEnded) {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if in != 1 {
		t.Errorf("%d got in", in)
	}

	late, err := service.SignInHere(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	service.here.until = time.Now().Add(-time.Second)
	ended("after a minute", late)
}

func TestTwoFirstNamesMakeOneAccount(t *testing.T) {
	t.Parallel()
	service, pool := startHere(t)
	var wait sync.WaitGroup
	for _, name := range []string{"Ana", "Bo", "Cem"} {
		wait.Go(func() {
			if _, err := service.SignInHere(t.Context(), name); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	var people int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&people); err != nil || people != 1 {
		t.Errorf("%d people, %v", people, err)
	}
}

// Such as a server that somebody started in a terminal before, or a team's server that was moved here.
func TestTheAppOpensNobodyElsesAccount(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	here := New(pool, false)
	if state, err := here.StartHere(t.Context(), nil); err != nil || state != WithPassword {
		t.Fatalf("%q %v", state, err)
	}
	if code, err := here.SignInHere(t.Context(), "Ana"); !errors.Is(err, ErrNeedsPassword) || code != "" {
		t.Errorf("%v", err)
	}
	for _, ask := range []func(context.Context) (string, error){here.OpenHere, here.ResetHere} {
		if code, err := ask(t.Context()); !errors.Is(err, ErrNobodysHere) || code != "" {
			t.Errorf("%v", err)
		}
	}
	if _, _, err := here.SignIn(t.Context(), "ana@example.com", goodPassword, "127.0.0.1"); err != nil {
		t.Errorf("signing in as usual: %v", err)
	}
}

func TestOnlyTheAppsServerSignsInWithoutAPassword(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	if _, err := service.SignInHere(t.Context(), "Ana"); !errors.Is(err, ErrNotHere) {
		t.Errorf("sign in: %v", err)
	}
	if _, _, err := service.UseOneTimeCode(t.Context(), ""); !errors.Is(err, ErrNotHere) {
		t.Errorf("code: %v", err)
	}
	if _, err := service.AddPassword(t.Context(), "", "ana@example.com", goodPassword); !errors.Is(err, ErrNotHere) {
		t.Errorf("password: %v", err)
	}
}

func TestAPasswordIsAddedOnce(t *testing.T) {
	t.Parallel()
	service, pool := startHere(t)
	ana, first := signInHere(t, service, "Ana")
	_, second := signInHere(t, service, "")

	// An account without an address or a password can't be opened with an empty one.
	for _, email := range []string{"", " ", "ana@example.com"} {
		if _, _, err := service.SignIn(t.Context(), email, "", "127.0.0.1"); !errors.Is(err, ErrWrongCredentials) {
			t.Errorf("%q: %v", email, err)
		}
		if _, _, err := service.CreateReset(t.Context(), email); !errors.Is(err, ErrNoAccount) {
			t.Errorf("reset %q: %v", email, err)
		}
	}
	for _, wrong := range [][2]string{{"ana", goodPassword}, {"", goodPassword}, {"ana@example.com", "short"}} {
		if _, err := service.AddPassword(t.Context(), first, wrong[0], wrong[1]); !errors.As(err, &InvalidError{}) {
			t.Errorf("%q: %v", wrong, err)
		}
	}
	if _, err := service.AddPassword(t.Context(), "made up", "ana@example.com", goodPassword); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("a stranger: %v", err)
	}

	// Two at the same moment: one counts, whole.
	type try struct {
		session, email string
		err            error
	}
	results := make(chan try, 2)
	for _, one := range []try{{first, "ana@example.com", nil}, {second, "other@example.com", nil}} {
		go func() {
			_, one.err = service.AddPassword(t.Context(), one.session, one.email, goodPassword)
			results <- one
		}()
	}
	won, lost := <-results, <-results
	if won.err != nil {
		won, lost = lost, won
	}
	// The other one is refused, or was already signed out by the first.
	if won.err != nil || !errors.Is(lost.err, ErrHasPassword) && !errors.Is(lost.err, ErrNotSignedIn) {
		t.Fatalf("%v and %v", won.err, lost.err)
	}
	if now, _, err := service.SignedIn(t.Context(), won.session); err != nil || now.Email != won.email {
		t.Errorf("%+v %v", now, err)
	}
	if _, _, err := service.SignedIn(t.Context(), lost.session); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("the other sign-in still works: %v", err)
	}
	if again, _, err := service.SignIn(t.Context(), won.email, goodPassword, "127.0.0.1"); err != nil || again.ID != ana.ID {
		t.Errorf("%+v %v", again, err)
	}
	if _, err := service.AddPassword(t.Context(), won.session, "new@example.com", goodPassword); !errors.Is(err, ErrHasPassword) {
		t.Errorf("a second time: %v", err)
	}

	// From now on a start keeps the sign-ins, and the way back after a forgotten password stays open.
	next := New(pool, false)
	if state, err := next.StartHere(t.Context(), nil); err != nil || state != WithPassword {
		t.Fatalf("%q %v", state, err)
	}
	if _, _, err := next.SignedIn(t.Context(), won.session); err != nil {
		t.Errorf("signed out by a start: %v", err)
	}
	if code, err := next.SignInHere(t.Context(), ""); !errors.Is(err, ErrNeedsPassword) || code != "" {
		t.Errorf("the app's own start opened an account with a password: %v", err)
	}
	code, err := next.OpenHere(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if again, _, err := next.UseOneTimeCode(t.Context(), code); err != nil || again.ID != ana.ID {
		t.Errorf("%+v %v", again, err)
	}
}

func TestAForgottenPasswordIsReplacedOnlyThroughTheApp(t *testing.T) {
	t.Parallel()
	service, pool := startHere(t)
	added := 0
	service.here.added = func() { added++ }
	refused := func(what string, s *Service, want error) {
		t.Helper()
		for _, ask := range []func(context.Context) (string, error){s.OpenHere, s.ResetHere} {
			if code, err := ask(t.Context()); !errors.Is(err, want) || code != "" {
				t.Errorf("%s: %v", what, err)
			}
		}
	}
	refused("nobody yet", service, ErrNobodysHere)
	ana, session := signInHere(t, service, "Ana")
	refused("only a name", service, ErrNobodysHere)
	refused("a server that the app didn't start", New(pool, false), ErrNotHere)
	if _, err := service.AddPassword(t.Context(), session, "ana@example.com", goodPassword); err != nil || added != 1 {
		t.Fatalf("%v, told %d times", err, added)
	}
	if err := service.RequestReset(t.Context(), "ana@example.com", "127.0.0.1"); !errors.Is(err, ErrAskApp) {
		t.Errorf("the page's own form: %v", err)
	}

	// Whoever came in with a click still needs the present password on the page.
	open, err := service.OpenHere(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, opened, err := service.UseOneTimeCode(t.Context(), open)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ResetPassword(t.Context(), open, "another good password"); !errors.Is(err, ErrResetLinkEnded) {
		t.Errorf("the code that opens the account sets a password: %v", err)
	}

	if err := service.ChangePassword(t.Context(), opened, "a guess", "another good password"); !errors.Is(err, ErrWrongPasswordHere) {
		t.Errorf("changing the password on the page: %v", err)
	}

	code, err := service.ResetHere(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.UseOneTimeCode(t.Context(), code); !errors.Is(err, ErrOneTimeCodeEnded) {
		t.Errorf("the code for a password opens the account: %v", err)
	}
	if err := service.ResetPassword(t.Context(), code, "another good password"); err != nil {
		t.Fatal(err)
	}
	if err := service.ResetPassword(t.Context(), code, goodPassword); !errors.Is(err, ErrResetLinkEnded) {
		t.Errorf("a second time: %v", err)
	}
	if _, _, err := service.SignedIn(t.Context(), opened); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("still signed in: %v", err)
	}
	if again, _, err := service.SignIn(t.Context(), "ana@example.com", "another good password", "127.0.0.1"); err != nil || again.ID != ana.ID {
		t.Errorf("%+v %v", again, err)
	}
}

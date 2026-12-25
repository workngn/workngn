package accounts

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestGuessingCodesIsSlowedDown(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, true)
	ana := signUp(t, service)
	guess := func() error { return service.CountCodeGuess(t.Context(), ana.ID) }
	right := func() {
		t.Helper()
		if err := guess(); err != nil {
			t.Fatal(err)
		}
		if err := service.TakeBackCodeGuess(t.Context(), ana.ID); err != nil {
			t.Fatal(err)
		}
	}
	for n := range 5 {
		if err := guess(); err != nil {
			t.Fatalf("wrong guess %d: %v", n+1, err)
		}
		if n < 4 {
			right() // a guesser's own code in between must not reset the count
		}
	}
	if wait := waitOf(t, guess()); wait <= 25*time.Second || wait > 30*time.Second {
		t.Fatalf("wait %v, want 30 seconds", wait)
	}
	// Someone else isn't affected, and neither is signing in.
	if err := service.CountCodeGuess(t.Context(), "someone else"); err != nil {
		t.Error(err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1"); err != nil {
		t.Error(err)
	}

	age(t, pool, "sign_in_attempts", "last_attempt", "31 seconds")
	right()
	right() // looking a code up and then connecting are two guesses, without a wait in between
	if err := guess(); err != nil {
		t.Fatal(err)
	}
	if wait := waitOf(t, guess()); wait <= 55*time.Second || wait > time.Minute {
		t.Errorf("wait %v after one more wrong guess, want a minute", wait)
	}
}

func TestNewCodesAreLimitedPerAddress(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	signUp(t, service)
	for range 20 {
		if err := service.CountNewCode(t.Context(), "10.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	waitOf(t, service.CountNewCode(t.Context(), "10.0.0.1"))
	if err := service.CountNewCode(t.Context(), "10.0.0.2"); err != nil {
		t.Errorf("another address: %v", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1"); err != nil {
		t.Errorf("signing in from the same address: %v", err)
	}
	// One visitor often owns thousands of small IPv6 networks, which all start the same.
	for n := range 20 {
		if err := service.CountNewCode(t.Context(), fmt.Sprintf("2001:db8:1:%x::1", n)); err != nil {
			t.Fatal(err)
		}
	}
	waitOf(t, service.CountNewCode(t.Context(), "2001:db8:1:ffff::1"))
	if err := service.CountNewCode(t.Context(), "2001:db8:2::1"); err != nil {
		t.Errorf("another network: %v", err)
	}
	if err := service.CountNewCode(t.Context(), "::ffff:10.0.0.2"); err != nil {
		t.Errorf("a normal address in the IPv6 form: %v", err)
	}
	waitOf(t, service.CountNewCode(t.Context(), "::ffff:10.0.0.1")) // the same as 10.0.0.1
}

// The steps that others add to a reset are saved with it, or nothing is.
func TestAResetHasFurtherSteps(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	ana, session, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	link, problem := createReset(t, service, ana.Email), errors.New("no")
	service.AlsoOnReset(func(_ context.Context, _ pgx.Tx, userID string) error {
		if userID != ana.ID {
			t.Errorf("a step for %s", userID)
		}
		return problem
	})
	if err := service.ResetPassword(t.Context(), link, newPassword); !errors.Is(err, problem) {
		t.Errorf("err=%v", err)
	}
	if _, _, err := service.SignedIn(t.Context(), session); err != nil {
		t.Errorf("half of the reset was saved: %v", err)
	}
	problem = nil
	if err := service.ResetPassword(t.Context(), link, newPassword); err != nil {
		t.Error(err)
	}
}

func TestLockSignInSaysWhoItIs(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, true)
	ana, code, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	lock := func(code string) (account Account, err error) {
		err = pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			account, err = LockSignIn(t.Context(), tx, code)
			return err
		})
		return account, err
	}
	if got, err := lock(code); err != nil || got != ana {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := lock("made up"); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("a made-up code: %v", err)
	}
	age(t, pool, "sessions", "last_used_at", "31 days")
	if _, err := lock(code); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("an old session: %v", err)
	}
}

// A change that locked the sign-in finishes before a reset or a sign-out. If the reset or
// sign-out came first, the change waits, and then learns that nobody is signed in.
func TestLockSignInTakesTurns(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(ctx context.Context, service *Service, reset, session string) error{
		"reset": func(ctx context.Context, s *Service, reset, _ string) error {
			return s.ResetPassword(ctx, reset, newPassword)
		},
		"sign out": func(ctx context.Context, s *Service, _, session string) error {
			_, err := s.SignOut(ctx, session)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, pool := newService(t, true)
			ana, code, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword)
			if err != nil {
				t.Fatal(err)
			}
			change, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer change.Rollback(context.Background())
			if _, err := LockSignIn(t.Context(), change, code); err != nil {
				t.Fatal(err)
			}
			reset, ended := createReset(t, service, ana.Email), make(chan error, 1)
			go func() { ended <- end(t.Context(), service, reset, code) }()
			waitUntilBlocked(t, pool, ended)
			if err := change.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-ended; err != nil {
				t.Fatal(err)
			}

			_, code, err = service.SignIn(t.Context(), ana.Email, map[string]string{"reset": newPassword, "sign out": goodPassword}[name], "10.0.0.1")
			if err != nil {
				t.Fatal(err)
			}
			ending, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer ending.Rollback(context.Background())
			if _, err := ending.Exec(t.Context(), "DELETE FROM sessions"); err != nil {
				t.Fatal(err)
			}
			locked := make(chan error, 1)
			go func() {
				locked <- pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
					_, err := LockSignIn(t.Context(), tx, code)
					return err
				})
			}()
			waitUntilBlocked(t, pool, locked)
			if err := ending.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-locked; !errors.Is(err, ErrNotSignedIn) {
				t.Errorf("err=%v, want ErrNotSignedIn", err)
			}
		})
	}
}

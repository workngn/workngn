package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/database"
	"workbench/internal/dbtest"
)

const goodPassword = "correct horse battery"

func TestOnlyTheFirstPersonCanSignUp(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	results := make(chan error, 8)
	for i := range 8 { // all at the same moment
		go func() {
			_, _, err := service.SignUp(t.Context(), "Ana", fmt.Sprintf("ana%d@example.com", i), goodPassword)
			results <- err
		}()
	}
	created := 0
	for range 8 {
		switch err := <-results; {
		case err == nil:
			created++
		case !errors.Is(err, ErrSignUpClosed):
			t.Error(err)
		}
	}
	if created != 1 {
		t.Fatalf("%d accounts were created, want 1", created)
	}
}

// Someone else's sign-up is saved while ours is halfway. Ours must wait, and then be refused.
func TestSignUpWaitsForAnotherSignUp(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	other, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback(t.Context())
	if _, err := other.Exec(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ('Bo', 'bo@example.com', '-')"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, _, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword)
		result <- err
	}()
	waitUntilBlocked(t, pool, result)
	if err := other.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrSignUpClosed) {
		t.Fatalf("err=%v, want ErrSignUpClosed", err)
	}
}

// If joining the workspace fails, the account must not exist either.
func TestInvitedSignUpIsAllOrNothing(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	refused := errors.New("the link was cancelled a moment ago")
	for _, want := range []error{refused, nil} { // the second try, with the same email, must work
		_, code, err := service.SignUpInvited(t.Context(), "Bo", "bo@example.com", goodPassword, func(_ context.Context, tx pgx.Tx, userID string) error {
			var there bool
			if err := tx.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)", userID).Scan(&there); err != nil || !there {
				t.Errorf("joining runs before the account exists: %v", err)
			}
			return want
		})
		if !errors.Is(err, want) || (code == "") != (want != nil) {
			t.Fatalf("code %q, err=%v, want %v", code, err, want)
		}
	}
	var people int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&people); err != nil || people != 2 {
		t.Fatalf("%d people, want 2 (%v)", people, err)
	}
}

func TestPasswordByteLimit(t *testing.T) {
	if err := checkPassword(strings.Repeat("é", 512)); err != nil {
		t.Fatal(err)
	}
	if err := checkPassword(strings.Repeat("é", 513)); err == nil || err.Error() != "Use a shorter password. The limit is 1,024 bytes. Some characters take more than one byte." {
		t.Errorf("over the limit: %v", err)
	}
}

func TestSignUpRefusesBadDetails(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	for name, tt := range map[string]struct{ name, email, password string }{
		"no name":                    {"  ", "ana@example.com", goodPassword},
		"name too long":              {strings.Repeat("a", 81), "ana@example.com", goodPassword},
		"name with a hidden zero":    {"Ana\x00", "ana@example.com", goodPassword},
		"name that can't be seen":    {"\u200b\u3164", "ana@example.com", goodPassword},
		"no email":                   {"Ana", "", goodPassword},
		"not an email":               {"Ana", "ana", goodPassword},
		"email with a name around":   {"Ana", "Ana <ana@example.com>", goodPassword},
		"email too long":             {"Ana", strings.Repeat("a", 250) + "@example.com", goodPassword},
		"password of 11 characters":  {"Ana", "ana@example.com", "12345678901"},
		"password of 11 long emojis": {"Ana", "ana@example.com", strings.Repeat("🐎", 11)},
		"huge password":              {"Ana", "ana@example.com", strings.Repeat("a", 1025)},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := service.SignUp(t.Context(), tt.name, tt.email, tt.password)
			var invalid InvalidError
			if !errors.As(err, &invalid) || invalid.Message == "" {
				t.Fatalf("err=%v, want an InvalidError", err)
			}
		})
	}
}

func TestAnEmailHasOneAccount(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	account, _, err := service.SignUp(t.Context(), " Ana ", " Ana@Example.com ", goodPassword)
	if err != nil || account.ID == "" || account.Name != "Ana" || account.Email != "Ana@Example.com" {
		t.Fatalf("%+v %v", account, err)
	}
	if _, _, err := service.SignUp(t.Context(), "Other", "ana@example.COM", goodPassword); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("err=%v, want ErrEmailTaken", err)
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	created := signUp(t, service)
	account, code, err := service.SignIn(t.Context(), "ANA@example.com", goodPassword, "10.0.0.1")
	if err != nil || account != created {
		t.Fatalf("%+v %v", account, err)
	}
	if got, _, err := service.SignedIn(t.Context(), code); err != nil || got != created {
		t.Fatalf("%+v %v", got, err)
	}
	// Both answers must be the same, so nobody can find out who has an account.
	for _, email := range []string{"ana@example.com", "nobody@example.com", "not an email\x00"} {
		if _, _, err := service.SignIn(t.Context(), email, "wrong password", "10.0.0.1"); !errors.Is(err, ErrWrongCredentials) {
			t.Errorf("%q: err=%v, want ErrWrongCredentials", email, err)
		}
	}
}

func TestGuessingIsSlowedDown(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	for _, email := range []string{"ana@example.com", "nobody@example.com"} {
		// 30 guesses at the same moment: only 5 may be checked.
		results := make(chan error, 30)
		for i := range 30 {
			go func() {
				_, _, err := service.SignIn(t.Context(), email, "wrong password", fmt.Sprintf("10.0.0.%d", i))
				results <- err
			}()
		}
		checked := 0
		for range 30 {
			if err := <-results; errors.Is(err, ErrWrongCredentials) {
				checked++
			} else {
				waitOf(t, err)
			}
		}
		if checked != 5 {
			t.Errorf("%s: %d guesses were checked, want 5", email, checked)
		}
	}

	// Even the right password has to wait now.
	_, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.1.1")
	if wait := waitOf(t, err); wait <= 0 || wait > 30*time.Second {
		t.Errorf("wait %v, want up to 30 seconds", wait)
	}

	// Each further wrong guess doubles the wait, up to 15 minutes.
	for _, want := range []time.Duration{1, 2, 4, 8, 15, 15} {
		age(t, pool, "sign_in_attempts", "last_attempt", "16 minutes")
		if _, _, err := service.SignIn(t.Context(), "ana@example.com", "wrong password", "10.0.1.1"); !errors.Is(err, ErrWrongCredentials) {
			t.Fatal(err)
		}
		_, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.1.1")
		if wait := waitOf(t, err); wait > want*time.Minute || wait < want*time.Minute-5*time.Second {
			t.Errorf("wait %v, want about %v", wait, want*time.Minute)
		}
	}

	// After the wait the right password works, and the count starts again.
	age(t, pool, "sign_in_attempts", "last_attempt", "16 minutes")
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.1.1"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, _, err := service.SignIn(t.Context(), "ana@example.com", "wrong password", "10.0.1.1"); !errors.Is(err, ErrWrongCredentials) {
			t.Fatal(err)
		}
	}
}

func TestOneAddressCannotTryManyAccounts(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	for range 25 { // signing in correctly never counts against an office that shares one address
		if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		if _, _, err := service.SignIn(t.Context(), fmt.Sprintf("p%d@example.com", i), "wrong password", "10.0.0.1"); !errors.Is(err, ErrWrongCredentials) {
			t.Fatal(i, err)
		}
	}
	_, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1")
	waitOf(t, err)
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.2"); err != nil {
		t.Fatalf("another address must still work: %v", err)
	}
}

// Another attempt from the same address is saved while ours waits for it. Below the limit, that
// must never look like an attempt that came too early.
func TestAttemptsAtTheSameMomentAreNotRefused(t *testing.T) {
	t.Parallel()
	for name, attempt := range map[string]func(*Service) error{
		"signing in": func(s *Service) error {
			_, _, err := s.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1")
			return err
		},
		"asking for a link": func(s *Service) error { return s.RequestReset(t.Context(), "ana@example.com", "10.0.0.1") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, pool := newService(t, false)
			signUp(t, service)
			setUpMail(service)
			_, err := pool.Exec(t.Context(), "INSERT INTO sign_in_attempts (key, attempts) VALUES ('address:10.0.0.1', 1), ('reset-address:10.0.0.1', 1)")
			if err != nil {
				t.Fatal(err)
			}
			other, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer other.Rollback(t.Context())
			change := func() {
				if _, err := other.Exec(t.Context(), "UPDATE sign_in_attempts SET attempts = 2, last_attempt = clock_timestamp()"); err != nil {
					t.Fatal(err)
				}
			}
			change()
			result := make(chan error, 1)
			go func() { result <- attempt(service) }()
			waitUntilBlocked(t, pool, result)
			change() // now it is later than the start of the one that waits
			if err := other.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-result; err != nil {
				t.Error(err)
			}
			if err := service.Wait(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
}

// 40 at the same moment from one address: exactly the 20 free ones get through, no fewer and no more.
func TestTheLimitIsExactAtTheSameMoment(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	setUpMail(service)
	results := make(chan error, 40)
	for i := range 40 {
		go func() { results <- service.RequestReset(t.Context(), fmt.Sprintf("p%d@example.com", i), "10.0.0.1") }()
	}
	accepted := 0
	for range 40 {
		if err := <-results; err == nil {
			accepted++
		} else {
			waitOf(t, err)
		}
	}
	if accepted != 20 {
		t.Errorf("%d got through, want 20", accepted)
	}
	if err := service.Wait(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestSessions(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	signIn := func() string {
		_, code, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	laptop, phone := signIn(), signIn()

	var stored int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE code_hash = $1", []byte(phone)).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("the secret code itself is stored: %d %v", stored, err)
	}

	if ended, err := service.SignOut(t.Context(), laptop); err != nil || !ended {
		t.Fatal(ended, err)
	}
	for _, code := range []string{laptop, "", "made up"} {
		if _, _, err := service.SignedIn(t.Context(), code); !errors.Is(err, ErrNotSignedIn) {
			t.Errorf("%q: err=%v, want ErrNotSignedIn", code, err)
		}
	}

	// Using it keeps it alive: after 29 days it is renewed, so 29 more days are fine.
	for _, step := range []struct {
		age     string
		renewed bool
	}{{"0 days", false}, {"29 days", true}, {"0 days", false}, {"29 days", true}} {
		age(t, pool, "sessions", "last_used_at", step.age)
		_, renewed, err := service.SignedIn(t.Context(), phone)
		if err != nil || renewed != step.renewed {
			t.Fatalf("%s: renewed=%v err=%v", step.age, renewed, err)
		}
	}
	age(t, pool, "sessions", "last_used_at", "31 days")
	if _, _, err := service.SignedIn(t.Context(), phone); !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("after 31 unused days: err=%v, want ErrNotSignedIn", err)
	}
}

func TestCleanUpKeepsWhatIsNeeded(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service) // one session
	service.SignIn(t.Context(), "ana@example.com", "wrong password", "10.0.0.1")
	count := func(table string) (n int) {
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	clean := func() {
		if err := service.CleanUp(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	clean()
	if count("sessions") != 1 || count("sign_in_attempts") != 2 {
		t.Fatal("it deleted something that is still needed")
	}
	age(t, pool, "sessions", "last_used_at", "31 days")
	age(t, pool, "sign_in_attempts", "last_attempt", "2 hours")
	clean()
	if count("sessions") != 0 || count("sign_in_attempts") != 0 {
		t.Fatal("it kept something old")
	}
}

func TestPasswordsAreHashed(t *testing.T) {
	t.Parallel()
	one, two := hashPassword(goodPassword), hashPassword(goodPassword)
	if one == two || strings.Contains(one, goodPassword) {
		t.Fatal("equal passwords must have different hashes that don't show the password")
	}
	if !passwordMatches(one, goodPassword) || passwordMatches(one, goodPassword+" ") || passwordMatches("broken", goodPassword) {
		t.Fatal("wrong result")
	}
}

// The tests use a cheap hash. The real server must not, and a password from there must still work.
func TestTheRealHashIsExpensive(t *testing.T) {
	t.Parallel()
	if memory, rounds := cost(false); memory < 19*1024 || rounds < 2 {
		t.Errorf("only %d KB and %d rounds", memory, rounds)
	}
	const real = "$argon2id$v=19$m=19456,t=2,p=1$pvMgtVq9UD7Fabv+HSEWbQ$KJdjQTYUoYS+u/Anr2m/V6vcrKKaCHngIYniAZsQ7CU"
	if !passwordMatches(real, goodPassword) || passwordMatches(real, goodPassword+" ") {
		t.Error("a password from the real server doesn't work")
	}
}

func newService(t *testing.T, openSignUp bool) (*Service, *pgxpool.Pool) {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return New(pool, openSignUp), pool
}

func signUp(t *testing.T, service *Service) Account {
	t.Helper()
	account, _, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	return account
}

// age makes every line of a table look older, instead of really waiting.
func age(t *testing.T, pool *pgxpool.Pool, table, column, by string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "UPDATE "+table+" SET "+column+" = now() - $1::text::interval", by); err != nil {
		t.Fatal(err)
	}
}

func waitOf(t *testing.T, err error) time.Duration {
	t.Helper()
	var tooMany TooManyAttemptsError
	if !errors.As(err, &tooMany) {
		t.Fatalf("err=%v, want a TooManyAttemptsError", err)
	}
	return tooMany.Wait
}

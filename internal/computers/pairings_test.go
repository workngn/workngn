package computers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/members"
)

var laptop = Details{Name: "Anas-MacBook", System: "macOS (arm64)", Version: "dev"}

func TestPairing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	if len(code) != 9 || code[4] != '-' || strings.Trim(code, alphabet+"-") != "" {
		t.Fatalf("code %q", code)
	}
	var stored string
	if err := w.pool.QueryRow(t.Context(), "SELECT p::text || encode(code_hash, 'escape') || encode(key_hash, 'escape') FROM pairings AS p").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, code) || strings.Contains(stored, strings.ReplaceAll(code, "-", "")) {
		t.Error("the code itself is stored")
	}
	if got, err := w.service.Question(t.Context(), key); err != nil || got != (Question{}) {
		t.Fatalf("before anyone entered it: %+v %v", got, err)
	}

	typed := " " + strings.ToLower(strings.ReplaceAll(code, "-", " ")) // as people do
	if got, err := w.service.Look(t.Context(), w.acme, w.ana.ID, typed); err != nil || got.Name != laptop.Name || got.System != laptop.System {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := w.service.Question(t.Context(), key); got != (Question{}) {
		t.Fatalf("looking must not claim: %+v", got)
	}
	id, err := w.claim(t, w.ana, code)
	if err != nil {
		t.Fatal(err)
	}
	want := Question{Name: "Ana", Email: "ana@example.com", Workspace: "Acme"}
	if got, err := w.service.Question(t.Context(), key); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	w.expectState(t, w.ana, id, Asked)
	if list := w.list(t); len(list) != 0 {
		t.Fatalf("connected without a yes: %+v", list)
	}

	signals, done := w.log.Subscribe(w.acme)
	defer done()
	for range 2 { // the first reply may get lost, so the runner asks again
		if got, err := w.service.Accept(t.Context(), key); err != nil || got != (Connected{Computer: laptop.Name, Workspace: "Acme"}) {
			t.Fatalf("%+v %v", got, err)
		}
	}
	w.expectState(t, w.ana, id, Yes)
	list := w.list(t)
	if len(list) != 1 || list[0].Name != laptop.Name || list[0].OwnerName != "Ana" || list[0].OwnerID != w.ana.ID || list[0].Disconnected || time.Since(list[0].LastSeenAt) > time.Minute {
		t.Fatalf("%+v", list)
	}
	changes, err := w.log.After(t.Context(), w.acme, 0)
	if err != nil || len(changes) != 1 || changes[0].Kind != events.ComputersChanged || len(signals) != 1 {
		t.Errorf("%+v %v, signals %d", changes, err, len(signals))
	}
	if list, err := w.service.List(t.Context(), w.other); err != nil || len(list) != 0 {
		t.Errorf("another workspace sees %+v %v", list, err)
	}
	// Someone else can't ask how it went.
	if _, err := w.service.State(t.Context(), w.acme, w.bo.ID, id); !errors.Is(err, ErrCodeEnded) {
		t.Errorf("Bo asks: %v", err)
	}
}

func TestBadCodesGetTheSameAnswer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	codes := map[string]string{"made up": "BBBB-BBBB", "too short": "BBBB", "empty": "", "not letters": "1234-5678", "long": strings.Repeat("B", 5000)}
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	codes["entered by someone else"] = code
	key, code = w.start(t)
	w.mustClaim(t, w.ana, code)
	if _, err := w.service.Accept(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	codes["used"] = code
	key, code = w.start(t)
	if err := w.service.Refuse(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	codes["refused"] = code
	_, code = w.start(t)
	w.expire(t, code)
	codes["expired"] = code
	for name, code := range codes {
		w.forgetGuesses(t)
		if _, err := w.service.Look(t.Context(), w.acme, w.bo.ID, code); err != ErrCodeEnded {
			t.Errorf("%s: looking gives %v", name, err)
		}
		if _, err := w.claim(t, w.bo, code); err != ErrCodeEnded {
			t.Errorf("%s: connecting gives %v", name, err)
		}
	}
}

func TestGuessesAreSlowedDown(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, code := w.start(t)
	for n := range 5 {
		var err error
		if n%2 == 0 {
			_, err = w.service.Look(t.Context(), w.acme, w.bo.ID, "BBBB-BBBB")
		} else {
			_, err = w.claim(t, w.bo, "BBBB-BBBB")
		}
		if err != ErrCodeEnded {
			t.Fatal(err)
		}
		if n == 4 {
			break
		}
		if _, err := w.service.Look(t.Context(), w.acme, w.bo.ID, code); err != nil {
			t.Fatal(err)
		}
	}
	var tooMany accounts.TooManyAttemptsError
	if _, err := w.service.Look(t.Context(), w.acme, w.bo.ID, code); !errors.As(err, &tooMany) {
		t.Errorf("looking: %v, want to wait", err)
	}
	if _, err := w.claim(t, w.bo, code); !errors.As(err, &tooMany) {
		t.Errorf("connecting: %v, want to wait", err)
	}
	w.mustClaim(t, w.ana, code) // Ana didn't guess
}

func TestNewCodesAreLimited(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for range 20 {
		w.start(t)
	}
	var tooMany accounts.TooManyAttemptsError
	if _, err := w.service.Start(t.Context(), HashKey("k"), laptop, "10.0.0.1"); !errors.As(err, &tooMany) {
		t.Errorf("err=%v, want to wait", err)
	}
}

func TestBadDetailsAreRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, bad := range map[string]Details{
		"no name":            {"", "macOS", "dev"},
		"a long name":        {strings.Repeat("a", 81), "macOS", "dev"},
		"a new line":         {"a\nb", "macOS", "dev"},
		"hidden characters":  {"a\u202eb", "macOS", "dev"},
		"no system":          {"a", "", "dev"},
		"a control sequence": {"a", "macOS", "\x1b[2J"},
		"a blank letter":     {"a\u3164b", "macOS", "dev"},
		"a blank symbol":     {"a\u2800b", "macOS", "dev"},
		"another blank":      {"a\uffa0b", "macOS", "dev"},
		"a long gap":         {"a  b", "macOS", "dev"},
	} {
		if _, err := w.service.Start(t.Context(), HashKey(name), bad, "10.0.0.1"); !errors.Is(err, ErrBadDetails) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.service.Start(t.Context(), HashKey("k"), Details{"Ana’s Mac", "macOS", "1.2"}, "10.0.0.1"); err != nil {
		t.Error(err)
	}
}

func TestTwoPeopleOneCode(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for round := range 20 {
		w.forgetGuesses(t)
		key, code := w.start(t)
		results := make(chan error, 2)
		for _, who := range []person{w.ana, w.bo} {
			go func() {
				_, err := w.claim(t, who, code)
				results <- err
			}()
		}
		got := []error{<-results, <-results}
		if !slices.Contains(got, nil) || !slices.Contains(got, error(ErrCodeEnded)) {
			t.Fatalf("round %d: %v", round, got)
		}
		question, err := w.service.Question(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		winner := map[string]person{"Ana": w.ana, "Bo": w.bo}[question.Name]
		if _, err := w.claim(t, winner, code); err != nil { // pressed again, because the answer got lost
			t.Fatalf("round %d: %s again: %v", round, question.Name, err)
		}
	}
	// The same person in another workspace isn't the same claim.
	w.forgetGuesses(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	if _, err := w.service.Claim(t.Context(), w.ana.session, w.other, w.ana.ID, code); err != ErrCodeEnded {
		t.Errorf("err=%v", err)
	}
	if got, _ := w.service.Question(t.Context(), key); got.Workspace != "Acme" {
		t.Errorf("moved to %+v", got)
	}
}

func TestNothingWithoutAYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	yes := func(key KeyHash, want error) {
		t.Helper()
		if _, err := w.service.Accept(t.Context(), key); err != want {
			t.Errorf("a yes gives %v, want %v", err, want)
		}
	}
	refused, code := w.start(t)
	id := w.mustClaim(t, w.ana, code)
	for range 2 {
		if err := w.service.Refuse(t.Context(), refused); err != nil {
			t.Fatal(err)
		}
	}
	yes(refused, ErrCodeEnded) // a no is final
	w.expectState(t, w.ana, id, No)
	if _, err := w.service.Question(t.Context(), refused); err != ErrCodeEnded {
		t.Errorf("after a no: %v", err)
	}

	late, code := w.start(t)
	id = w.mustClaim(t, w.ana, code)
	w.expire(t, code)
	yes(late, ErrCodeEnded)
	w.expectState(t, w.ana, id, Ended)
	if _, err := w.service.Question(t.Context(), late); err != ErrCodeEnded {
		t.Errorf("after 10 minutes: %v", err)
	}

	unclaimed, _ := w.start(t)
	yes(unclaimed, ErrCodeEnded)
	yes(HashKey("made up"), ErrUnknownKey)
	if _, err := w.service.Question(t.Context(), HashKey("made up")); err != ErrUnknownKey {
		t.Errorf("err=%v", err)
	}
	if err := w.service.Refuse(t.Context(), HashKey("made up")); err != ErrUnknownKey {
		t.Errorf("err=%v", err)
	}
	if list := w.list(t); len(list) != 0 {
		t.Errorf("connected: %+v", list)
	}
}

// A no after a yes comes too late, and must not say that nothing was connected.
func TestANoAfterAYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	if _, err := w.service.Accept(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	if err := w.service.Refuse(t.Context(), key); err != ErrCodeEnded {
		t.Errorf("err=%v", err)
	}
	if len(w.list(t)) != 1 {
		t.Error("the computer is gone")
	}
}

// The code runs out while the yes waits for something else to be saved.
func TestAYesThatWaitedTooLong(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	w.exec(t, "UPDATE pairings SET expires_at = clock_timestamp() + interval '1 second'")
	gate := w.hold(t, "SELECT 1 FROM pairings FOR UPDATE")
	answered := w.accept(t, key)
	w.waitForLock(t, answered)
	for left := true; left; { // until the database's own clock says it's over
		if err := w.pool.QueryRow(t.Context(), "SELECT expires_at > clock_timestamp() FROM pairings").Scan(&left); err != nil {
			t.Fatal(err)
		}
	}
	if err := gate.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-answered; err != ErrCodeEnded {
		t.Errorf("err=%v", err)
	}
	if list := w.list(t); len(list) != 0 {
		t.Errorf("connected: %+v", list)
	}
}

func TestRemovedBeforeTheYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.bo, code)
	removal := w.hold(t, "UPDATE members SET removed_at = now() WHERE user_id = '"+w.bo.ID+"'")
	answered := w.accept(t, key)
	w.waitForLock(t, answered)
	if err := removal.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-answered; err != ErrCodeEnded {
		t.Errorf("err=%v", err)
	}
	if list := w.list(t); len(list) != 0 {
		t.Errorf("connected: %+v", list)
	}
}

func TestOnlyMembersWhoAreSignedIn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	if _, err := w.service.Look(t.Context(), w.other, w.bo.ID, code); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("looking from outside: %v", err)
	}
	if _, err := w.service.Claim(t.Context(), w.bo.session, w.other, w.bo.ID, code); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("connecting from outside: %v", err)
	}
	for name, session := range map[string]string{"made up": "made up", "someone else's": w.ana.session} {
		if _, err := w.service.Claim(t.Context(), session, w.acme, w.bo.ID, code); !errors.Is(err, accounts.ErrNotSignedIn) {
			t.Errorf("a session that is %s: %v", name, err)
		}
	}
	if got, err := w.service.Question(t.Context(), key); err != nil || got != (Question{}) {
		t.Errorf("%+v %v", got, err)
	}
}

// Whoever presses Connect while the password is being reset gets nothing.
func TestConnectingDuringAReset(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, code := w.start(t)
	reset := w.hold(t, "DELETE FROM sessions WHERE user_id = '"+w.ana.ID+"'") // as a reset does
	claimed := make(chan error, 1)
	go func() {
		_, err := w.claim(t, w.ana, code)
		claimed <- err
	}()
	w.waitForLock(t, claimed)
	if err := reset.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-claimed; !errors.Is(err, accounts.ErrNotSignedIn) {
		t.Errorf("err=%v", err)
	}
}

// A finished reset ends the codes that the person entered, in every workspace. Nobody else's.
func TestAResetEndsWaitingCodes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first, code := w.start(t)
	id := w.mustClaim(t, w.ana, code)
	second, code := w.start(t)
	if _, err := w.service.Claim(t.Context(), w.ana.session, w.other, w.ana.ID, code); err != nil {
		t.Fatal(err)
	}
	bos, code := w.start(t)
	w.mustClaim(t, w.bo, code)
	w.reset(t, w.resetLink(t))
	for _, key := range []KeyHash{first, second} {
		if _, err := w.service.Question(t.Context(), key); err != ErrCodeEnded {
			t.Errorf("the question is still open: %v", err)
		}
		if _, err := w.service.Accept(t.Context(), key); err != ErrCodeEnded {
			t.Errorf("a yes after the reset: %v", err)
		}
	}
	w.expectState(t, w.ana, id, Ended)
	if _, err := w.service.Accept(t.Context(), bos); err != nil {
		t.Errorf("Bo's yes: %v", err)
	}
	if list := w.list(t); len(list) != 1 || list[0].OwnerName != "Bo" {
		t.Errorf("%+v", list)
	}
}

// The reset has begun, but isn't saved, when someone says yes or presses Connect. Both wait.
func TestAResetComesFirst(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	link := w.resetLink(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	_, other := w.start(t)
	// A last step that has to wait keeps the reset from finishing.
	w.people.AlsoOnReset(func(ctx context.Context, tx pgx.Tx, _ string) error {
		_, err := tx.Exec(ctx, "SELECT 1 FROM workspaces FOR UPDATE")
		return err
	})
	last := w.hold(t, "SELECT 1 FROM workspaces FOR UPDATE")
	reset := make(chan error, 1)
	go func() { reset <- w.people.ResetPassword(t.Context(), link, newPassword) }()
	w.waitForLocks(t, 1)
	answered := w.accept(t, key)
	claimed := make(chan error, 1)
	go func() {
		_, err := w.claim(t, w.ana, other)
		claimed <- err
	}()
	w.waitForLocks(t, 3)
	if err := last.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-reset; err != nil {
		t.Fatal(err)
	}
	if err := <-answered; err != ErrCodeEnded {
		t.Errorf("the yes: %v", err)
	}
	if err := <-claimed; !errors.Is(err, accounts.ErrNotSignedIn) {
		t.Errorf("Connect: %v", err)
	}
	if list := w.list(t); len(list) != 0 {
		t.Errorf("connected: %+v", list)
	}
}

// Connect, the yes and a reset at the same moment. Whatever the order, a code that wasn't
// answered before the reset is worth nothing after it.
func TestConnectingAtTheMomentOfAReset(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for round := range 20 {
		w.forgetGuesses(t)
		link := w.resetLink(t)
		key, code := w.start(t)
		done := make(chan error, 2)
		go func() { done <- w.people.ResetPassword(t.Context(), link, newPassword) }()
		go func() {
			_, err := w.claim(t, w.ana, code)
			if errors.Is(err, accounts.ErrNotSignedIn) {
				err = nil
			}
			done <- err
		}()
		if err := errors.Join(<-done, <-done); err != nil {
			t.Fatal(err)
		}
		if _, err := w.service.Accept(t.Context(), key); err != ErrCodeEnded {
			t.Fatalf("round %d: a yes after the reset: %v", round, err)
		}
		var err error
		if _, w.ana.session, err = w.people.SignIn(t.Context(), "ana@example.com", newPassword, "10.0.0.9"); err != nil {
			t.Fatal(err)
		}
	}
}

// The yes and the reset at the same moment. If the yes was first, the reset undoes it.
func TestAYesAtTheMomentOfAReset(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for round := range 20 {
		w.forgetGuesses(t)
		link := w.resetLink(t)
		key, code := w.start(t)
		w.mustClaim(t, w.ana, code)
		if round%2 == 0 {
			if _, err := w.service.Accept(t.Context(), key); err != nil {
				t.Fatal(err)
			}
		}
		reset := make(chan error, 1)
		go func() { reset <- w.people.ResetPassword(t.Context(), link, newPassword) }()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		var err error
		for err == nil { // keep racing repeated answers against the reset
			_, err = w.service.Accept(ctx, key)
		}
		cancel()
		if errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("waiting for the reset to end the pairing code")
		}
		if err != ErrCodeEnded {
			t.Fatal(err)
		}
		if err := <-reset; err != nil {
			t.Fatal(err)
		}
		for _, computer := range w.list(t) {
			if !computer.Disconnected {
				t.Fatalf("still connected: %+v", computer)
			}
		}
		if _, w.ana.session, err = w.people.SignIn(t.Context(), "ana@example.com", newPassword, "10.0.0.9"); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.list(t)) == 0 {
		t.Error("no yes was ever first, so this tested nothing")
	}
}

// Signing out doesn't take a code back: the person at the computer still decides. But nobody can
// press Connect any more, also if the signing out was only just under way.
func TestSigningOut(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	_, other := w.start(t)
	ending := w.hold(t, "DELETE FROM sessions WHERE user_id = '"+w.ana.ID+"'") // as signing out does
	claimed := make(chan error, 1)
	go func() {
		_, err := w.claim(t, w.ana, other)
		claimed <- err
	}()
	w.waitForLock(t, claimed)
	if err := ending.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-claimed; !errors.Is(err, accounts.ErrNotSignedIn) {
		t.Errorf("Connect after signing out: %v", err)
	}
	if _, err := w.service.Accept(t.Context(), key); err != nil {
		t.Errorf("a yes after signing out: %v", err)
	}
	if len(w.list(t)) != 1 {
		t.Errorf("%+v", w.list(t))
	}
}

// The real limit, with real lines in the table.
func TestTenThousandCodesWait(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec(t, `INSERT INTO pairings (code_hash, key_hash, name, system, version, expires_at)
		SELECT sha256(n::text::bytea), sha256(n::text::bytea), 'x', 'x', 'x', now() + interval '5 minutes' FROM generate_series(1, 9999) AS n`)
	w.start(t) // the last place
	var tooMany accounts.TooManyAttemptsError
	if _, err := w.service.Start(t.Context(), HashKey("one more"), laptop, "10.0.0.2"); !errors.As(err, &tooMany) {
		t.Errorf("one more than 10,000: %v", err)
	}
}

func TestAKeyWorksForOneTry(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	again := func(when string, key KeyHash) {
		t.Helper()
		if _, err := w.service.Start(t.Context(), key, laptop, "10.0.0.1"); !errors.Is(err, ErrKeyUsed) {
			t.Errorf("%s: %v", when, err)
		}
	}
	key, code := w.start(t)
	again("while its code waits", key)
	w.mustClaim(t, w.ana, code)
	if err := <-w.accept(t, key); err != nil {
		t.Fatal(err)
	}
	again("after the yes", key)
	w.exec(t, "DELETE FROM pairings") // cleaned up. The computer still has the key
	again("while the computer has it", key)
	w.exec(t, "UPDATE computers SET disconnected_at = now()")
	again("after disconnecting", key)
}

// However many addresses someone has, only so many codes can wait at once.
func TestOnlySoManyCodesWait(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.service.waitingLimit = 5
	start := func(n int) error {
		_, err := w.service.Start(t.Context(), HashKey(fmt.Sprint(n)), laptop, fmt.Sprintf("10.0.1.%d", n))
		return err
	}
	results := make(chan error, 20)
	for n := range 20 {
		go func() { results <- start(n) }()
	}
	started := 0
	for range 20 {
		var tooMany accounts.TooManyAttemptsError
		if err := <-results; err == nil {
			started++
		} else if !errors.As(err, &tooMany) {
			t.Fatal(err)
		}
	}
	if started != 5 {
		t.Errorf("%d started, want 5", started)
	}
	var addresses int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM sign_in_attempts").Scan(&addresses); err != nil {
		t.Fatal(err)
	}
	for n := 30; n < 40; n++ {
		if start(n) == nil {
			t.Fatal("one more started")
		}
	}
	var after int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM sign_in_attempts").Scan(&after); err != nil || after != addresses {
		t.Errorf("refused computers still fill the list of addresses: %d, then %d %v", addresses, after, err)
	}
	// Ended codes make room, and the next start deletes them.
	w.exec(t, "UPDATE pairings SET expires_at = now()")
	if err := start(50); err != nil {
		t.Error(err)
	}
	var left int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM pairings").Scan(&left); err != nil || left != 1 {
		t.Errorf("%d codes left %v, want 1", left, err)
	}
}

func TestCleanUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, waiting := w.start(t)
	key, justEnded := w.start(t)
	w.mustClaim(t, w.ana, justEnded)
	if _, err := w.service.Accept(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	w.expire(t, justEnded) // the page may still ask how it went
	_, old := w.start(t)
	w.exec(t, "UPDATE pairings SET expires_at = now() - interval '61 minutes' WHERE code_hash = $1", hashCode(old))
	if err := w.service.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM pairings WHERE code_hash = ANY($1)",
		[][]byte{hashCode(waiting), hashCode(justEnded)}).Scan(&left); err != nil || left != 2 {
		t.Errorf("left=%d err=%v", left, err)
	}
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM pairings").Scan(&left); err != nil || left != 2 {
		t.Errorf("left=%d err=%v", left, err)
	}
	if len(w.list(t)) != 1 {
		t.Error("the computer is gone")
	}
	// A computer that never got the reply to its yes can still find out, days later.
	w.exec(t, "DELETE FROM pairings")
	if got, err := w.service.Accept(t.Context(), key); err != nil || got.Workspace != "Acme" {
		t.Errorf("%+v %v", got, err)
	}
	w.exec(t, "UPDATE computers SET disconnected_at = now()")
	if _, err := w.service.Accept(t.Context(), key); err != ErrUnknownKey {
		t.Errorf("after disconnecting: %v", err)
	}
}

func TestCodes(t *testing.T) {
	t.Parallel()
	letters := map[rune]int{}
	for range 20000 {
		for _, letter := range newCode() {
			letters[letter]++
		}
	}
	if len(letters) != len(alphabet)+1 {
		t.Fatalf("%d different characters", len(letters))
	}
	// A fifth of the 160,000 letters, give or take 160. The easy mistake, a random byte divided by
	// 20, gives only 30,000.
	if n := letters['V'] + letters['W'] + letters['X'] + letters['Z']; n < 31000 || n > 33000 {
		t.Errorf("the last 4 letters came %d times, want about 32,000", n)
	}
}

// world is Acme with its owner Ana and its member Bo, and another workspace of Ana's.
type world struct {
	service     *Service
	people      *accounts.Service
	pool        *pgxpool.Pool
	log         *events.Log
	acme, other string
	ana, bo     person
	keys        int
}

type person struct{ ID, session string }

func newWorld(t *testing.T) *world {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log, people := events.New(pool), accounts.New(pool, true)
	w := &world{service: New(pool, log, people), people: people, pool: pool, log: log}
	for name, who := range map[string]*person{"Ana": &w.ana, "Bo": &w.bo} {
		account, session, err := people.SignUp(t.Context(), name, strings.ToLower(name)+"@example.com", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		*who = person{account.ID, session}
	}
	for name, id := range map[string]*string{"Acme": &w.acme, "Other": &w.other} {
		if err := pool.QueryRow(t.Context(), "INSERT INTO workspaces (name) VALUES ($1) RETURNING id::text", name).Scan(id); err != nil {
			t.Fatal(err)
		}
		w.exec(t, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'owner')", *id, w.ana.ID)
	}
	w.exec(t, "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, w.bo.ID)
	return w
}

func (w *world) start(t *testing.T) (key KeyHash, code string) {
	t.Helper()
	w.keys++
	key = HashKey(strings.Repeat("k", w.keys))
	code, err := w.service.Start(t.Context(), key, laptop, "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return key, code
}

func (w *world) claim(t *testing.T, who person, code string) (id string, err error) {
	return w.service.Claim(t.Context(), who.session, w.acme, who.ID, code)
}

func (w *world) mustClaim(t *testing.T, who person, code string) (id string) {
	t.Helper()
	id, err := w.claim(t, who, code)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) accept(t *testing.T, key KeyHash) <-chan error {
	answered := make(chan error, 1)
	go func() {
		_, err := w.service.Accept(t.Context(), key)
		answered <- err
	}()
	return answered
}

func (w *world) expectState(t *testing.T, who person, id string, want State) {
	t.Helper()
	if got, err := w.service.State(t.Context(), w.acme, who.ID, id); err != nil || got != want {
		t.Errorf("state %q %v, want %q", got, err, want)
	}
}

func (w *world) list(t *testing.T) []Computer {
	t.Helper()
	list, err := w.service.List(t.Context(), w.acme)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (w *world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (w *world) expire(t *testing.T, code string) {
	t.Helper()
	w.exec(t, "UPDATE pairings SET expires_at = now() WHERE code_hash = $1", hashCode(code))
}

// forgetGuesses also forgets how many codes were made.
func (w *world) forgetGuesses(t *testing.T) {
	t.Helper()
	w.exec(t, "DELETE FROM sign_in_attempts")
}

const newPassword = "a brand new password"

// resetLink returns the secret code of a reset link for Ana.
func (w *world) resetLink(t *testing.T) string {
	t.Helper()
	_, link, err := w.people.CreateReset(t.Context(), "ana@example.com")
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func (w *world) reset(t *testing.T, link string) {
	t.Helper()
	if err := w.people.ResetPassword(t.Context(), link, newPassword); err != nil {
		t.Fatal(err)
	}
}

// waitForLocks returns once this many things in the test's database wait for their turn.
func (w *world) waitForLocks(t *testing.T, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(5 * time.Millisecond) {
		var waiting int
		if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("couldn't see whether something waits for a lock: %v", err)
		}
		if waiting == want {
			return
		}
	}
	t.Fatalf("never %d waiting", want)
}

// hold runs a change and keeps its locks until the result is committed.
func (w *world) hold(t *testing.T, sql string) pgx.Tx {
	t.Helper()
	gate, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gate.Rollback(context.Background()) })
	if _, err := gate.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
	return gate
}

// waitForLock returns once something in the test's database waits for its turn.
func (w *world) waitForLock(t *testing.T, result <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(5 * time.Millisecond) {
		select {
		case err := <-result:
			t.Fatalf("it didn't wait: %v", err)
		default:
		}
		var waiting bool
		if err := w.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatalf("couldn't see whether something waits for a lock: %v", err)
		}
		if waiting {
			return
		}
	}
	t.Fatal("nothing waits")
}

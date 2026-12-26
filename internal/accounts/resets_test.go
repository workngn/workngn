package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/config"
	"workbench/internal/mail"
	"workbench/internal/mailtest"
)

const newPassword = "a brand new password"

func TestAResetLinkWorksOnce(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, true)
	signUp(t, service)
	_, laptop, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	_, bo, err := service.SignUp(t.Context(), "Bo", "bo@example.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 { // Ana tries to remember it, until she has to wait
		service.SignIn(t.Context(), "ana@example.com", "wrong password", "10.0.0.2")
	}

	code := createReset(t, service, "ANA@example.com")
	var stored string
	if err := pool.QueryRow(t.Context(), "SELECT r::text || encode(code_hash, 'escape') FROM password_resets AS r").Scan(&stored); err != nil || strings.Contains(stored, code) {
		t.Fatalf("the secret code itself is stored: %q %v", stored, err)
	}

	// A password that isn't allowed changes nothing, and the link still works.
	var invalid InvalidError
	for _, bad := range []string{"12345678901", strings.Repeat("a", 1025)} {
		if err := service.ResetPassword(t.Context(), code, bad); !errors.As(err, &invalid) {
			t.Fatalf("err=%v, want an InvalidError", err)
		}
	}
	if _, _, err := service.SignedIn(t.Context(), laptop); err != nil {
		t.Fatal(err)
	}
	if err := service.ResetPassword(t.Context(), code, newPassword); err != nil {
		t.Fatal(err)
	}

	if _, _, err := service.SignedIn(t.Context(), laptop); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("her laptop is still signed in: %v", err)
	}
	if _, _, err := service.SignedIn(t.Context(), bo); err != nil {
		t.Errorf("someone else was signed out: %v", err)
	}
	// Whoever has the link owns the account, so the wait for wrong guesses is over.
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", newPassword, "10.0.0.3"); err != nil {
		t.Errorf("the new password doesn't work: %v", err)
	}
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.3"); !errors.Is(err, ErrWrongCredentials) {
		t.Errorf("the old password: err=%v, want ErrWrongCredentials", err)
	}
	if _, _, err := service.SignIn(t.Context(), "bo@example.com", goodPassword, "10.0.0.3"); err != nil {
		t.Errorf("someone else's password changed: %v", err)
	}
	if err := service.ResetPassword(t.Context(), code, goodPassword); !errors.Is(err, ErrResetLinkEnded) {
		t.Errorf("the second use: err=%v, want ErrResetLinkEnded", err)
	}
}

func TestResetLinksEnd(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	if _, _, err := service.CreateReset(t.Context(), "nobody@example.com"); !errors.Is(err, ErrNoAccount) {
		t.Errorf("err=%v, want ErrNoAccount", err)
	}
	older := createReset(t, service, "ana@example.com")
	newer := createReset(t, service, "ana@example.com")
	expectEnded := func(name, code string) {
		t.Helper()
		if err := service.ResetPassword(t.Context(), code, newPassword); !errors.Is(err, ErrResetLinkEnded) {
			t.Errorf("%s: err=%v, want ErrResetLinkEnded", name, err)
		}
	}
	expectEnded("replaced by a newer link", older)
	expectEnded("no code", "")
	expectEnded("made up", "made up")

	pass := func(by string) { // time passes
		if _, err := pool.Exec(t.Context(), "UPDATE password_resets SET expires_at = expires_at - $1::text::interval", by); err != nil {
			t.Fatal(err)
		}
	}
	pass("61 minutes")
	expectEnded("after 61 minutes", newer)
	pass("-2 minutes")
	if err := service.ResetPassword(t.Context(), newer, newPassword); err != nil {
		t.Errorf("after 59 minutes: %v", err)
	}
}

// Two people, or one impatient person, use the same link at the same moment.
func TestOneLinkUsedAtTheSameMoment(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	for round := range 5 {
		code := createReset(t, service, "ana@example.com")
		type result struct {
			password string
			err      error
		}
		results := make(chan result, 4)
		for i := range 4 {
			go func() {
				password := fmt.Sprintf("new password %d of round %d", i, round)
				results <- result{password, service.ResetPassword(t.Context(), code, password)}
			}()
		}
		var worked []string
		for range 4 {
			switch got := <-results; {
			case got.err == nil:
				worked = append(worked, got.password)
			case !errors.Is(got.err, ErrResetLinkEnded):
				t.Error(got.err)
			}
		}
		if len(worked) != 1 {
			t.Fatalf("it worked %d times, want once", len(worked))
		}
		if _, _, err := service.SignIn(t.Context(), "ana@example.com", worked[0], "10.0.0.1"); err != nil {
			t.Fatalf("the password that was accepted doesn't work: %v", err)
		}
	}
}

// Someone signs in with the old password while it is being changed. They must not stay signed in.
func TestSigningInDuringAReset(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	reset, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer reset.Rollback(t.Context())
	if _, err := reset.Exec(t.Context(), "UPDATE users SET password_hash = $1", hashPassword(newPassword)); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.0.1")
		result <- err
	}()
	waitUntilBlocked(t, pool, result)
	// It already holds its attempts. A reset takes them first too, so the two never wait for each other.
	var free int
	err = pool.QueryRow(t.Context(), "SELECT count(*) FROM (SELECT 1 FROM sign_in_attempts WHERE key = 'email:ana@example.com' FOR UPDATE SKIP LOCKED) AS f").Scan(&free)
	if err != nil || free != 0 {
		t.Errorf("signing in locked the person before the attempts (%v)", err)
	}
	if err := reset.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrWrongCredentials) {
		t.Fatalf("err=%v, want ErrWrongCredentials", err)
	}
}

// A sign-in with the old password is almost saved when the reset starts. It must end too.
func TestAResetEndsASignInThatIsBeingSaved(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	ana := signUp(t, service)
	code := createReset(t, service, "ana@example.com")
	signIn, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer signIn.Rollback(t.Context())
	if _, err := signIn.Exec(t.Context(), "SELECT 1 FROM users FOR SHARE"); err != nil {
		t.Fatal(err)
	}
	if _, err := signIn.Exec(t.Context(), "INSERT INTO sessions (code_hash, user_id) VALUES ('new', $1)", ana.ID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- service.ResetPassword(t.Context(), code, newPassword) }()
	waitUntilBlocked(t, pool, result)
	if err := signIn.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d browsers are still signed in (%v)", left, err)
	}
}

// Signing in locks the attempts, then the person. A reset must do the same, or both could wait
// for each other until the database ends one of them.
func TestAResetLocksInTheSameOrderAsSigningIn(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	service.SignIn(t.Context(), "ana@example.com", "wrong password", "10.0.0.1")
	code := createReset(t, service, "ana@example.com")
	signIn, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer signIn.Rollback(t.Context())
	if _, err := signIn.Exec(t.Context(), "DELETE FROM sign_in_attempts"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- service.ResetPassword(t.Context(), code, newPassword) }()
	waitUntilBlocked(t, pool, result)
	if _, err := signIn.Exec(t.Context(), "SELECT 1 FROM users FOR SHARE NOWAIT"); err != nil {
		t.Errorf("the reset already holds the person: %v", err)
	}
	signIn.Rollback(t.Context())
	if err := <-result; err != nil {
		t.Error(err)
	}
}

func TestFewEmailsAreSentAtOnce(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	people := signUpMany(t, service, 6)
	sender := slowSender{started: make(chan time.Time), finish: make(chan struct{})}
	service.SetUpMail(sender, "https://chat.example.com")
	for _, email := range people[:4] {
		ask(t, service, email)
		<-sender.started
	}

	// The wait for a turn has an end, so emails can't pile up for ever.
	usual := service.mailWait
	if usual < time.Minute || usual > 10*time.Minute {
		t.Errorf("emails wait up to %v for their turn", usual)
	}
	service.mailWait = time.Millisecond
	hanging, giveUp := context.WithCancel(t.Context())
	defer time.AfterFunc(5*time.Second, giveUp).Stop() // so a fault fails the test instead of hanging it
	if err := service.mailReset(hanging, people[4]); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err=%v, want it to give up", err)
	}
	service.mailWait = usual

	ask(t, service, people[5])
	select {
	case <-sender.started:
		t.Fatal("a fifth email is being sent at the same time")
	case <-time.After(100 * time.Millisecond): // A fifth send must stay quiet until a sender is free.
	}

	// The server stops waiting for emails when it has to.
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := service.Wait(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("err=%v, want context.Canceled", err)
	}

	// The fifth gets its full time, however long it waited for the others.
	free := time.Now()
	sender.finish <- struct{}{}
	deadline := <-sender.started
	if deadline.Before(free.Add(15*time.Second)) || deadline.After(time.Now().Add(15*time.Second)) {
		t.Errorf("it may take %v, want 15 seconds", deadline.Sub(free))
	}
	close(sender.finish)
	if err := service.Wait(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestAShortOutageLosesNoEmail(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	if len(service.mailPauses) < 3 || service.mailPauses[len(service.mailPauses)-1] <= service.mailPauses[0] {
		t.Errorf("pauses %v, want a few that grow", service.mailPauses)
	}
	service.mailPauses = []time.Duration{0, 0, 0}
	server := (&mailtest.Server{Down: 2, DropAfter: 1}).Start(t)
	service.SetUpMail(mail.New(config.Mail{Server: server.Address, From: "workbench@example.com"}), "https://chat.example.com")
	ask(t, service, "ana@example.com")
	if err := service.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if server.Visits() != 4 || len(server.Mails()) != 2 {
		t.Fatalf("%d visits and %d emails, want 4 and 2", server.Visits(), len(server.Mails()))
	}
	// The connection broke after the first email, so it came twice. It doesn't matter which one she opens.
	first, second := codeIn(t, (<-server.Mails()).Text), codeIn(t, (<-server.Mails()).Text)
	if first != second {
		t.Error("the two emails have different links, so one of them is dead")
	}
	if err := service.ResetPassword(t.Context(), second, newPassword); err != nil {
		t.Error(err)
	}
}

func TestEmailsAreNotTriedForEver(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	service.mailPauses = []time.Duration{0, 0, 0}
	for name, tt := range map[string]struct {
		answer string
		visits int
	}{"refused for now": {"450 later", 4}, "refused for good": {"550 never", 1}} {
		server := (&mailtest.Server{Refuse: map[string]string{"RCPT": tt.answer}}).Start(t)
		service.SetUpMail(mail.New(config.Mail{Server: server.Address, From: "workbench@example.com"}), "https://chat.example.com")
		err := service.mailReset(t.Context(), "ana@example.com")
		if err == nil || !strings.Contains(err.Error(), tt.answer[:3]) || server.Visits() != tt.visits {
			t.Errorf("%s: %d visits and err=%v, want %d visits", name, server.Visits(), err, tt.visits)
		}
	}
}

// Four emails wait for their next try. They must not hold up a fifth.
func TestAPauseHoldsUpNobody(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, true)
	people := signUpMany(t, service, 5)
	service.mailPauses = []time.Duration{time.Hour}
	tried, sent := make(chan string, 5), make(chan string, 1)
	service.SetUpMail(sendFunc(func(_ context.Context, to, _ string) error {
		if to == people[4] {
			sent <- to
			return nil
		}
		tried <- to
		return mail.ErrTemporary
	}), "https://chat.example.com")
	for _, email := range people[:4] {
		ask(t, service, email)
		<-tried
	}
	ask(t, service, people[4])
	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Error("it waits for the others")
	}
	service.StopMail()
	waitSoon(t, service)
}

// The link was used, or the administrator made a newer one, while an email waits for its next try.
func TestAnEndedLinkIsNotSentAgain(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	service.mailPauses = []time.Duration{0, 0}
	tries := 0
	service.SetUpMail(sendFunc(func(ctx context.Context, _, _ string) error {
		tries++
		createReset(t, service, "ana@example.com")
		return mail.ErrTemporary
	}), "https://chat.example.com")
	if err := service.mailReset(t.Context(), "ana@example.com"); err != nil || tries != 1 {
		t.Errorf("%d tries and err=%v, want 1", tries, err)
	}
}

// Someone asks again and again. Whatever the older emails are doing, the last one to leave has
// the link that works.
func TestTheNewestEmailHasTheWorkingLink(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	service.mailPauses = []time.Duration{time.Hour}
	defer waitSoon(t, service)
	defer service.StopMail()
	started := make(chan int, 3)
	var texts []string
	service.SetUpMail(sendFunc(func(ctx context.Context, _, text string) error {
		texts = append(texts, text) // the race detector notices if two are sent together
		started <- len(texts)
		switch len(texts) {
		case 1: // is on its way
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
				t.Error("the older email goes on")
			}
			select {
			case <-started:
				t.Error("the newer email didn't wait until the older one ended")
			case <-time.After(100 * time.Millisecond): // No new send may start while the old one is still running.
			}
			return ctx.Err()
		case 2: // waits for its next try
			return mail.ErrTemporary
		}
		return nil
	}), "https://chat.example.com")
	for i, email := range []string{"ana@example.com", "ANA@example.com", "ana@example.com"} {
		ask(t, service, email)
		select {
		case got := <-started:
			if got != i+1 {
				t.Fatalf("email %d, want %d", got, i+1)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("email %d never started", i+1)
		}
	}
	waitSoon(t, service)
	if err := service.ResetPassword(t.Context(), codeIn(t, texts[2]), newPassword); err != nil {
		t.Error(err)
	}
	if n := len(service.newest); n != 0 {
		t.Errorf("%d finished emails are remembered for ever", n)
	}
}

func ask(t *testing.T, service *Service, email string) {
	t.Helper()
	if err := service.RequestReset(t.Context(), email, "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
}

func waitSoon(t *testing.T, service *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := service.Wait(ctx); err != nil {
		t.Error(err)
	}
}

func signUpMany(t *testing.T, service *Service, n int) (emails []string) {
	t.Helper()
	for i := range n {
		emails = append(emails, fmt.Sprintf("p%d@example.com", i))
		if _, _, err := service.SignUp(t.Context(), "Someone", emails[i], goodPassword); err != nil {
			t.Fatal(err)
		}
	}
	return emails
}

func codeIn(t *testing.T, text string) string {
	t.Helper()
	_, code, found := strings.Cut(text, "https://chat.example.com/reset-password#")
	if !found {
		t.Fatalf("no link in %q", text)
	}
	code, _, _ = strings.Cut(code, "\n")
	return code
}

type sendFunc func(ctx context.Context, to, text string) error

func (f sendFunc) Send(ctx context.Context, to, _, text string) error { return f(ctx, to, text) }

// slowSender says when each email must be finished, and then waits for permission to finish it.
type slowSender struct {
	started chan time.Time
	finish  chan struct{}
}

func (s slowSender) Send(ctx context.Context, _, _, _ string) error {
	deadline, _ := ctx.Deadline() // without a limit, this is long ago
	select {
	case s.started <- deadline:
	case <-ctx.Done():
		return ctx.Err()
	}
	<-s.finish
	return nil
}

func TestOnlyRealAccountsGetAnEmail(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	mails := setUpMail(service)
	for _, email := range []string{"nobody@example.com", " ANA@example.com "} {
		if err := service.RequestReset(t.Context(), email, "10.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(mails) != 1 {
		t.Fatalf("%d emails, want 1", len(mails))
	}
	mail := <-mails
	if mail.to != "ana@example.com" { // the account's own address, not what someone typed
		t.Errorf("sent to %q", mail.to)
	}
	_, code, found := strings.Cut(mail.text, "https://chat.example.com/reset-password#")
	if !found {
		t.Fatalf("no link in %q", mail.text)
	}
	code, _, _ = strings.Cut(code, "\n")
	if err := service.ResetPassword(t.Context(), code, newPassword); err != nil {
		t.Errorf("the link in the email doesn't work: %v", err)
	}
	var invalid InvalidError
	if err := service.RequestReset(t.Context(), "not an email\r\n", "10.0.0.1"); !errors.As(err, &invalid) {
		t.Errorf("err=%v, want an InvalidError", err)
	}
}

func TestWithoutMailNothingIsPromised(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	for _, email := range []string{"ana@example.com", "nobody@example.com"} {
		if err := service.RequestReset(t.Context(), email, "10.0.0.1"); !errors.Is(err, ErrMailNotSetUp) {
			t.Errorf("%s: err=%v, want ErrMailNotSetUp", email, err)
		}
	}
}

func TestAskingForLinksIsSlowedDown(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	signUp(t, service)
	setUpMail(service)
	for _, email := range []string{"ana@example.com", "nobody@example.com"} { // both get the same answers
		for i := range 5 {
			if err := service.RequestReset(t.Context(), email, fmt.Sprintf("10.0.0.%d", i)); err != nil {
				t.Fatal(err)
			}
		}
		if wait := waitOf(t, service.RequestReset(t.Context(), email, "10.0.0.9")); wait <= 0 || wait > 30*time.Second {
			t.Errorf("%s: wait %v, want up to 30 seconds", email, wait)
		}
	}
	for i := range 20 {
		if err := service.RequestReset(t.Context(), fmt.Sprintf("p%d@example.com", i), "10.0.1.1"); err != nil {
			t.Fatal(i, err)
		}
	}
	waitOf(t, service.RequestReset(t.Context(), "another@example.com", "10.0.1.1"))

	// Asking for links never keeps anyone from signing in.
	if _, _, err := service.SignIn(t.Context(), "ana@example.com", goodPassword, "10.0.1.1"); err != nil {
		t.Error(err)
	}
	if err := service.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestCleanUpRemovesOldResetLinks(t *testing.T) {
	t.Parallel()
	service, pool := newService(t, false)
	signUp(t, service)
	createReset(t, service, "ana@example.com")
	for _, tt := range []struct{ expires, want string }{{"1 minute", "1"}, {"-1 minute", "0"}} {
		if _, err := pool.Exec(t.Context(), "UPDATE password_resets SET expires_at = now() + $1::text::interval", tt.expires); err != nil {
			t.Fatal(err)
		}
		if err := service.CleanUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		var left string
		if err := pool.QueryRow(t.Context(), "SELECT count(*)::text FROM password_resets").Scan(&left); err != nil || left != tt.want {
			t.Errorf("a link that expires in %s: %s left, want %s (%v)", tt.expires, left, tt.want, err)
		}
	}
}

func createReset(t *testing.T, service *Service, email string) (code string) {
	t.Helper()
	_, code, err := service.CreateReset(t.Context(), email)
	if err != nil || len(code) < 26 {
		t.Fatalf("code %q, err=%v", code, err)
	}
	return code
}

type sentMail struct{ to, text string }

// outbox keeps emails instead of sending them.
type outbox chan sentMail

func (o outbox) Send(_ context.Context, to, _, text string) error {
	o <- sentMail{to, text}
	return nil
}

func setUpMail(service *Service) outbox {
	mails := make(outbox, 100)
	service.SetUpMail(mails, "https://chat.example.com")
	return mails
}

// waitUntilBlocked returns when a task waits for a lock in the database. It must not finish before.
func waitUntilBlocked(t *testing.T, pool *pgxpool.Pool, result <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-result:
			t.Fatalf("it didn't wait: %v", err)
		default:
		}
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			t.Fatalf("couldn't see whether something waits for a lock: %v", err)
		}
	}
}

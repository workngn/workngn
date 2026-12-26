// Package accounts handles sign-up, sign-in and who is signed in.
package accounts

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
	"workbench/internal/names"
)

// SessionLength is how long a browser stays signed in after its last use.
const SessionLength = 30 * 24 * time.Hour

var (
	ErrSignUpClosed     = errors.New("new accounts need an invitation")
	ErrEmailTaken       = errors.New("the email already has an account")
	ErrWrongCredentials = errors.New("the email or password is wrong")
	ErrWrongPassword    = errors.New("wrong password")
	ErrNotSignedIn      = errors.New("not signed in")
	ErrNoAccountYet     = errors.New("nobody has an account yet")
	ErrSetupCodeNeeded  = errors.New("nobody has an account yet, and the first one needs the setup code")
	ErrWrongSetupCode   = errors.New("the setup code is missing or wrong")
)

// InvalidError says what is wrong with the details someone entered.
type InvalidError struct{ Message string }

func (e InvalidError) Error() string { return e.Message }

// Account is a person who can sign in. Email is empty while they have only a name, see here.go.
type Account struct{ ID, Name, Email string }

// Service does the work. Create it with New.
type Service struct {
	db         *pgxpool.Pool
	openSignUp bool
	setupHash  []byte // of the code that the first person needs. nil if they need none
	here       *here  // nil unless the app on the same computer started this server

	mail        Sender // nil if this server can't send email
	publicURL   string
	mailSlots   chan struct{}   // few emails are sent at once. The rest wait
	mailWait    time.Duration   // how long to go on trying one email
	mailPauses  []time.Duration // before each further try
	mailing     sync.WaitGroup
	mailContext context.Context    // ends when no more emails may be sent
	StopMail    context.CancelFunc // gives up every email that is still waiting
	newestMu    sync.Mutex
	newest      map[string]*resetMail // each person's latest request that isn't finished
	onReset     []ResetStep
}

// New returns a Service. Unless openSignUp is true, only the first person can sign up. A server that
// others can reach also calls RequireSetupCode.
func New(db *pgxpool.Pool, openSignUp bool) *Service {
	mailContext, stopMail := context.WithCancel(context.Background())
	return &Service{
		db: db, openSignUp: openSignUp,
		mailSlots: make(chan struct{}, 4), mailWait: 5 * time.Minute,
		mailPauses:  []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute},
		mailContext: mailContext, StopMail: stopMail, newest: map[string]*resetMail{},
	}
}

// SignUp creates an account and signs it in. The second result is the browser's secret code.
func (s *Service) SignUp(ctx context.Context, name, email, password string) (Account, string, error) {
	return s.signUp(ctx, name, email, password, "", nil)
}

// SignUpFirst is SignUp for the first person on a server, who has the setup code.
func (s *Service) SignUpFirst(ctx context.Context, name, email, password, setupCode string) (Account, string, error) {
	return s.signUp(ctx, name, email, password, setupCode, nil)
}

// SignUpInvited is for someone with an invite link, even when sign-up is closed. join must check
// the link and add the new person to the workspace. If it fails, no account is created.
func (s *Service) SignUpInvited(ctx context.Context, name, email, password string, join JoinFunc) (Account, string, error) {
	return s.signUp(ctx, name, email, password, "", join)
}

// JoinFunc adds a new person to a workspace, in the same step that creates their account.
type JoinFunc = func(ctx context.Context, tx pgx.Tx, userID string) error

// signUp needs either a join function or open sign-up.
func (s *Service) signUp(ctx context.Context, name, email, password, setupCode string, join JoinFunc) (Account, string, error) {
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	if err := checkDetails(name, email, password); err != nil {
		return Account{}, "", err
	}
	// Check before the slow hashing, and again below, when nobody else can get in between.
	if join == nil {
		if err := s.checkSignUpOpen(ctx, s.db, setupCode); err != nil {
			return Account{}, "", err
		}
	}
	hash := hashPassword(password)

	account := Account{Name: name, Email: email}
	var code string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Other sign-ups wait here, so two people can't both be the first.
		if _, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		if join == nil {
			if err := s.checkSignUpOpen(ctx, tx, setupCode); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, "INSERT INTO users (name, email, password_hash) VALUES ($1, $2, $3) RETURNING id::text",
			name, email, hash).Scan(&account.ID)
		if err != nil {
			return err
		}
		if join != nil {
			if err := join(ctx, tx, account.ID); err != nil {
				return err
			}
		}
		code, err = startSession(ctx, tx, account.ID)
		return err
	})
	var problem *pgconn.PgError
	if errors.As(err, &problem) && problem.ConstraintName == "users_email_key" {
		return Account{}, "", ErrEmailTaken
	}
	if err != nil {
		return Account{}, "", fmt.Errorf("sign up: %w", err)
	}
	return account, code, nil
}

// SignIn checks the password and signs the browser in. address is where the request came from.
func (s *Service) SignIn(ctx context.Context, email, password, address string) (Account, string, error) {
	email = strings.TrimSpace(email)
	if !validEmail(email) || len(password) > maxPassword {
		return Account{}, "", ErrWrongCredentials
	}
	if err := s.startAttempt(ctx, emailKey(email), addressKey(address)); err != nil {
		return Account{}, "", err
	}
	var account Account
	var hash string
	err := s.db.QueryRow(ctx, "SELECT id::text, name, email, password_hash FROM users WHERE email = $1", email).
		Scan(&account.ID, &account.Name, &account.Email, &hash)
	found := err == nil
	if errors.Is(err, pgx.ErrNoRows) {
		hash = nobodysHash()
	} else if err != nil {
		return Account{}, "", fmt.Errorf("find account: %w", err)
	}
	if !passwordMatches(hash, password) || !found {
		return Account{}, "", ErrWrongCredentials
	}

	var code string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := attemptSucceeded(ctx, tx, email, address); err != nil {
			return err
		}
		// The password may have been reset since we read it. FOR SHARE makes a reset that starts
		// now wait, and then it signs out this browser too.
		var same bool
		err := tx.QueryRow(ctx, "SELECT coalesce(password_hash = $1, false) FROM users WHERE id = $2 FOR SHARE", hash, account.ID).Scan(&same)
		if err != nil {
			return err
		}
		if !same {
			return ErrWrongCredentials
		}
		code, err = startSession(ctx, tx, account.ID)
		return err
	})
	if err != nil {
		return Account{}, "", fmt.Errorf("sign in: %w", err)
	}
	return account, code, nil
}

// ConfirmPassword checks the password of someone who is signed in, before something that can't be undone
// easily. Wrong ones are counted apart from signing in, so they keep nobody from doing that.
//
// An account with only a name has no password, so there is nothing to check, and the caller's own question has to
// be enough. Every other account needs the right one, also if none was sent.
func (s *Service) ConfirmPassword(ctx context.Context, userID, password string) error {
	_, err := s.confirm(ctx, userID, password)
	return err
}

// confirm is ConfirmPassword. It also returns the hash that it checked, which is nil if there is no password.
func (s *Service) confirm(ctx context.Context, userID, password string) (hash *string, err error) {
	key := "confirm-password:" + userID
	if err := s.countAlone(ctx, key, freeForEmail); err != nil {
		return nil, err
	}
	err = s.db.QueryRow(ctx, "SELECT password_hash FROM users WHERE id = $1", userID).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotSignedIn
	}
	if err != nil {
		return nil, fmt.Errorf("confirm password: %w", err)
	}
	if hash != nil && (len(password) > maxPassword || !passwordMatches(*hash, password)) {
		return nil, s.wrongPassword()
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM sign_in_attempts WHERE key = $1", key); err != nil {
		return nil, fmt.Errorf("forget wrong passwords: %w", err)
	}
	return hash, nil
}

// SignedIn returns the account behind a browser's code, or ErrNotSignedIn.
// renewed is true once a day: the browser should then keep its cookie for longer too.
func (s *Service) SignedIn(ctx context.Context, code string) (account Account, renewed bool, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT u.id::text, u.name, coalesce(u.email, ''), s.last_used_at < now() - interval '1 day'
		FROM sessions AS s JOIN users AS u ON u.id = s.user_id
		WHERE s.code_hash = $1 AND s.last_used_at > $2`, hashCode(code), time.Now().Add(-SessionLength)).
		Scan(&account.ID, &account.Name, &account.Email, &renewed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, false, ErrNotSignedIn
	}
	if err != nil {
		return Account{}, false, fmt.Errorf("check session: %w", err)
	}
	if renewed {
		// The session is good without this too. So if the disk is full, people can still read. The next request tries again.
		_, err = s.db.Exec(ctx, "UPDATE sessions SET last_used_at = now() WHERE code_hash = $1", hashCode(code))
	}
	return account, renewed && err == nil, nil
}

// LastSession returns the code whose session was used or started last. It's empty if none of them works.
func (s *Service) LastSession(ctx context.Context, codes []string) (string, error) {
	hashes := hashCodes(codes)
	var last []byte
	err := s.db.QueryRow(ctx, `
		SELECT code_hash FROM sessions WHERE code_hash = ANY($1) AND last_used_at > $2
		ORDER BY last_used_at DESC, code_hash LIMIT 1`, hashes, time.Now().Add(-SessionLength)).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("choose session: %w", err)
	}
	for i, hash := range hashes {
		if bytes.Equal(hash, last) {
			return codes[i], nil
		}
	}
	return "", nil
}

// SignOut makes a browser's codes useless, and says whether one of them had a session. Unknown codes are no error.
func (s *Service) SignOut(ctx context.Context, codes ...string) (ended bool, err error) {
	result, err := s.db.Exec(ctx, "DELETE FROM sessions WHERE code_hash = ANY($1)", hashCodes(codes))
	if err != nil {
		return false, fmt.Errorf("sign out: %w", err)
	}
	return result.RowsAffected() > 0, nil
}

// CleanUp deletes sessions, attempts and links that no longer matter.
func (s *Service) CleanUp(ctx context.Context) error {
	if _, err := s.db.Exec(ctx, "DELETE FROM sessions WHERE last_used_at < $1", time.Now().Add(-SessionLength)); err != nil {
		return fmt.Errorf("delete old sessions: %w", err)
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM sign_in_attempts WHERE last_attempt < now() - interval '1 hour'"); err != nil {
		return fmt.Errorf("delete old sign-in attempts: %w", err)
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM password_resets WHERE expires_at <= now()"); err != nil {
		return fmt.Errorf("delete old reset links: %w", err)
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM email_changes WHERE expires_at <= now()"); err != nil {
		return fmt.Errorf("delete old links for new email addresses: %w", err)
	}
	return nil
}

// querier is a connection pool or a transaction.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Service) checkSignUpOpen(ctx context.Context, db querier, setupCode string) error {
	if s.openSignUp {
		return nil
	}
	someone, before, err := anyAccount(ctx, db)
	switch {
	case err != nil:
		return err
	case someone:
		return ErrSignUpClosed
	case s.setupHash == nil && before: // the next start makes a code
		return ErrWrongSetupCode
	case s.setupHash != nil && !bytes.Equal(s.setupHash, hashCode(strings.ToUpper(strings.TrimSpace(setupCode)))):
		return ErrWrongSetupCode
	}
	return nil
}

// RequireSetupCode lets only someone with the code create the first account, so that no stranger can
// take over a new server. It returns the code to show to whoever started the server, and "" if none is
// needed. Only this Service knows it: a new start makes a new one. Call it before anyone can sign up.
func (s *Service) RequireSetupCode(ctx context.Context) (string, error) {
	if s.openSignUp {
		return "", nil
	}
	if someone, _, err := anyAccount(ctx, s.db); err != nil || someone {
		return "", err
	}
	code := rand.Text() // capital letters and digits
	s.setupHash = hashCode(code)
	return code, nil
}

// SetupLink opens the page that creates the first account, with the code already in it. Browsers never
// send the part after the #, so the code stays out of the logs of servers and proxies.
func SetupLink(pageAddress, code string) string {
	return pageAddress + "/sign-up#" + code
}

// CheckAnyAccount returns ErrNoAccountYet or ErrSetupCodeNeeded on a new server. Then the page starts
// with creating an account. It's ErrOpensInApp if only the app can do that.
func (s *Service) CheckAnyAccount(ctx context.Context) error {
	someone, before, err := anyAccount(ctx, s.db)
	switch {
	case err != nil || someone:
		return err
	case s.here != nil:
		return ErrOpensInApp
	case s.setupHash != nil, before && !s.openSignUp:
		return ErrSetupCodeNeeded
	}
	return ErrNoAccountYet
}

// anyAccount says whether somebody has an account, or had one before. If everybody has deleted theirs, this server
// had no reason to make a setup code when it started, and without one, any stranger could take it over. One question
// asks for both, because someone can sign up between two.
func anyAccount(ctx context.Context, db querier) (someone, before bool, err error) {
	err = db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE deleted_at IS NULL), EXISTS (SELECT 1 FROM users WHERE deleted_at IS NOT NULL)").Scan(&someone, &before)
	if err != nil {
		return false, false, fmt.Errorf("look for accounts: %w", err)
	}
	return someone, before, nil
}

func startSession(ctx context.Context, tx pgx.Tx, userID string) (string, error) {
	code := rand.Text() // 26 random characters, far too many to guess
	_, err := tx.Exec(ctx, "INSERT INTO sessions (code_hash, user_id) VALUES ($1, $2)", hashCode(code), userID)
	return code, err
}

// hashCode can be fast, unlike hashPassword, because nobody can guess a random code.
func hashCode(code string) []byte {
	hash := sha256.Sum256([]byte(code))
	return hash[:]
}

func hashCodes(codes []string) [][]byte {
	hashes := make([][]byte, len(codes))
	for i, code := range codes {
		hashes[i] = hashCode(code)
	}
	return hashes
}

const (
	minPassword = 12   // characters
	maxPassword = 1024 // bytes
)

var errInvalidEmail = InvalidError{"That isn't a valid email address."}

func checkDetails(name, email, password string) error {
	if err := checkName(name); err != nil {
		return err
	}
	if !validEmail(email) {
		return errInvalidEmail
	}
	return checkPassword(password)
}

func checkName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) || !names.Visible(name) {
		return InvalidError{"The name needs a visible character, and at most 80 in all."}
	}
	return nil
}

func checkPassword(password string) error {
	switch {
	case utf8.RuneCountInString(password) < minPassword:
		return InvalidError{"The password must have at least 12 characters."}
	case len(password) > maxPassword:
		return InvalidError{"Use a shorter password. The limit is 1,024 bytes. Some characters take more than one byte."}
	}
	return nil
}

func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && len(email) <= 254 && !strings.ContainsFunc(email, unicode.IsControl)
}

// ChangeName saves the signed-in person's name and tells every workspace they belong to.
func (s *Service) ChangeName(ctx context.Context, account Account, name string, log *events.Log) (Account, error) {
	name = strings.TrimSpace(name)
	if err := checkName(name); err != nil {
		return Account{}, err
	}
	var workspaces []string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			UPDATE users SET name = $2, former_names = CASE WHEN name = $2 THEN former_names
				ELSE (array_remove(former_names, name) || name)[greatest(cardinality(array_remove(former_names, name)) - 18, 1):] END -- the newest 20
			WHERE id = $1 AND deleted_at IS NULL RETURNING name, coalesce(email, '')`, account.ID, name).Scan(&account.Name, &account.Email)
		if errors.Is(err, pgx.ErrNoRows) { // they deleted their account in another tab
			return ErrNotSignedIn
		}
		if err != nil {
			return err
		}
		// Record locks each workspace until commit. Always take those locks in the same order.
		rows, err := tx.Query(ctx, "SELECT workspace_id::text FROM members WHERE user_id = $1 AND removed_at IS NULL ORDER BY workspace_id", account.ID)
		if err != nil {
			return err
		}
		workspaces, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range workspaces {
			if _, err := events.Record(ctx, tx, id, events.Event{Kind: events.MembersChanged}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Account{}, fmt.Errorf("change name: %w", err)
	}
	for _, id := range workspaces {
		log.Announce(id)
	}
	return account, nil
}

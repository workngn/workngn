package accounts

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// On somebody's own computer, the app starts the server and talks to it over a pipe that nobody else has.
// Over this pipe it can create the first account with only a name, and open it again. After a forgotten password it can
// open the account too, or let the person choose a new one. No request over the network can do any of this: a page only
// exchanges a code for a sign-in or a new password. Other servers have none of this.

var (
	ErrNotHere           = errors.New("this server wasn't started by the app on the same computer")
	ErrOneTimeCodeEnded  = errors.New("the one-time code was used, replaced or is too old")
	ErrOpensInApp        = errors.New("nobody can sign in here by hand. The app opens the account")
	ErrNeedsPassword     = errors.New("people sign in with a password here")
	ErrNobodysHere       = errors.New("no account with a password belongs to this computer")
	ErrWrongPasswordHere = errors.New("wrong password. The app helps if it is forgotten")
	ErrAskApp            = errors.New("this server sends no email. The app helps after a forgotten password")
	ErrHasPassword       = errors.New("the account has an email address and a password already")
)

// oneTimeCodeLength is how long the app has to open its link.
const oneTimeCodeLength = time.Minute

// here is what only a server that the app started has. The code is never saved.
type here struct {
	added  func() // the account got a password
	mu     sync.Mutex
	code   []byte // its hash. nil if there is none
	userID string
	until  time.Time
}

// Here says how somebody gets in on their own computer.
type Here string

const (
	Nobody       Here = "none"     // nobody has an account yet. SignInHere needs a name
	OnlyName     Here = "name"     // SignInHere opens the account
	WithPassword Here = "password" // people sign in on the page
)

// StartHere is for a server that the app started on the same computer. Call it before anyone can send a request.
// It calls added when the account with only a name got a password. It ends the sign-ins of an account with only a name: the app makes a new one at each start, and whoever
// got hold of an old one can't use it any more. Nobody can create the first account on the page then.
func (s *Service) StartHere(ctx context.Context, added func()) (Here, error) {
	if _, err := s.RequireSetupCode(ctx); err != nil { // nobody is told this code
		return "", err
	}
	_, err := s.db.Exec(ctx, "DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE email IS NULL)")
	if err != nil {
		return "", fmt.Errorf("end old sign-ins: %w", err)
	}
	s.here = &here{added: added}
	return s.whoIsHere(ctx)
}

func (s *Service) whoIsHere(ctx context.Context) (Here, error) {
	var someone, onlyName bool
	err := s.db.QueryRow(ctx, "SELECT count(*) > 0, count(*) FILTER (WHERE email IS NULL) > 0 FROM users WHERE deleted_at IS NULL").Scan(&someone, &onlyName)
	switch {
	case err != nil:
		return "", fmt.Errorf("look for accounts: %w", err)
	case onlyName:
		return OnlyName, nil
	case someone:
		return WithPassword, nil
	}
	return Nobody, nil
}

// SignInHere returns a one-time code that signs the app in, for one minute. A new code ends the one before.
// If nobody has an account, it creates one with this name. Otherwise the name doesn't matter. Only call it for the app.
// The app also calls it by itself, so it never opens an account with a password: whoever signed out there stays so.
func (s *Service) SignInHere(ctx context.Context, name string) (string, error) {
	if s.here == nil {
		return "", ErrNotHere
	}
	var userID string
	var password bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// The same lock as in signUp, so two people can't both be the first.
		if _, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, "SELECT id::text, password_hash IS NOT NULL FROM users WHERE on_this_computer").Scan(&userID, &password)
		if password {
			return ErrNeedsPassword
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if someone, _, err := anyAccount(ctx, tx); err != nil {
			return err
		} else if someone {
			return ErrNeedsPassword
		}
		name := strings.TrimSpace(name)
		if err := checkName(name); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "INSERT INTO users (name, on_this_computer) VALUES ($1, true) RETURNING id::text", name).Scan(&userID)
	})
	if err != nil {
		return "", fmt.Errorf("sign in on this computer: %w", err)
	}
	return s.here.newCode(userID), nil
}

// OpenHere is SignInHere for the account of this computer once it has a password. Only call it after a click in the
// app's own window, because it opens the account without the password.
func (s *Service) OpenHere(ctx context.Context) (string, error) {
	userID, _, err := s.whoseComputer(ctx)
	if err != nil {
		return "", err
	}
	return s.here.newCode(userID), nil
}

// ResetHere returns the code of a reset link for the account of this computer, see ResetLink. Only call it after a click
// in the app's own window. A page that is signed in can't get one, and needs the present password for a new one.
func (s *Service) ResetHere(ctx context.Context) (string, error) {
	_, email, err := s.whoseComputer(ctx)
	if err != nil {
		return "", err
	}
	_, code, err := s.CreateReset(ctx, email)
	return code, err
}

func (s *Service) whoseComputer(ctx context.Context) (userID, email string, err error) {
	if s.here == nil {
		return "", "", ErrNotHere
	}
	err = s.db.QueryRow(ctx, "SELECT id::text, email FROM users WHERE on_this_computer AND email IS NOT NULL").Scan(&userID, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNobodysHere
	} else if err != nil {
		return "", "", fmt.Errorf("look for the account of this computer: %w", err)
	}
	return userID, email, nil
}

// wrongPassword also says where the way back is, for somebody whom the app let in without their password.
func (s *Service) wrongPassword() error {
	if s.here != nil {
		return ErrWrongPasswordHere
	}
	return ErrWrongPassword
}

func (h *here) newCode(userID string) string {
	code := rand.Text() // 26 random characters, far too many to guess
	h.mu.Lock()
	defer h.mu.Unlock()
	h.code, h.userID, h.until = hashCode(code), userID, time.Now().Add(oneTimeCodeLength)
	return code
}

// OpenLink is what the app opens. Browsers never send the part after the #, so the code stays out of logs.
func OpenLink(pageAddress, code string) string { return pageAddress + "/open#" + code }

// UseOneTimeCode exchanges a code from SignInHere or OpenHere for a sign-in, once. The second result is the browser's secret code.
func (s *Service) UseOneTimeCode(ctx context.Context, code string) (Account, string, error) {
	if s.here == nil {
		return Account{}, "", ErrNotHere
	}
	userID, ok := s.here.take(code)
	if !ok {
		return Account{}, "", ErrOneTimeCodeEnded
	}
	account := Account{ID: userID}
	var session string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		if err := LockPerson(ctx, tx, userID); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, "SELECT name, coalesce(email, '') FROM users WHERE id = $1", userID).Scan(&account.Name, &account.Email)
		if err != nil {
			return err
		}
		session, err = startSession(ctx, tx, userID)
		return err
	})
	if err != nil {
		return Account{}, "", fmt.Errorf("use one-time code: %w", err)
	}
	return account, session, nil
}

// take returns whose code it is, and ends it. A wrong guess ends nothing, or anyone could keep the app out.
func (h *here) take(code string) (userID string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.code == nil || subtle.ConstantTimeCompare(h.code, hashCode(code)) != 1 {
		return "", false
	}
	h.code = nil
	return h.userID, time.Now().Before(h.until)
}

// IsHere says whether the app on the same computer started this server.
func (s *Service) IsHere() bool { return s.here != nil }

// CheckByHand returns ErrOpensInApp if nobody could sign in on the page, because no account has a password.
func (s *Service) CheckByHand(ctx context.Context) error {
	if s.here == nil {
		return nil
	}
	var someone bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE email IS NOT NULL)").Scan(&someone); err != nil {
		return fmt.Errorf("look for accounts with a password: %w", err)
	}
	if !someone {
		return ErrOpensInApp
	}
	return nil
}

// AddPassword gives an account that has only a name an email address and a password, once. session is the code of
// the browser that asks. It stays signed in, and every other one is signed out.
func (s *Service) AddPassword(ctx context.Context, session, email, password string) (Account, error) {
	if s.here == nil {
		return Account{}, ErrNotHere
	}
	email = strings.TrimSpace(email)
	if !validEmail(email) {
		return Account{}, errInvalidEmail
	}
	if err := checkPassword(password); err != nil {
		return Account{}, err
	}
	// Refuse others before the slow hashing. It's checked again below.
	account, _, err := s.SignedIn(ctx, session)
	if err != nil {
		return Account{}, err
	} else if account.Email != "" {
		return Account{}, ErrHasPassword
	}
	hash := hashPassword(password)
	account.Email = email
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// The person comes first, and then their sign-ins, as when resetting a password. Of two at the same
		// moment, the second waits here and then finds nothing.
		done, err := tx.Exec(ctx, "UPDATE users SET email = $1, password_hash = $2 WHERE id = $3 AND email IS NULL", email, hash, account.ID)
		if err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			return ErrHasPassword
		}
		if _, err := LockSignIn(ctx, tx, session); err != nil { // it can have ended meanwhile
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1 AND code_hash <> $2", account.ID, hashCode(session))
		return err
	})
	var problem *pgconn.PgError
	if errors.As(err, &problem) && problem.ConstraintName == "users_email_key" {
		return Account{}, ErrEmailTaken
	}
	if err != nil {
		return Account{}, fmt.Errorf("add email and password: %w", err)
	}
	if s.here.added != nil {
		s.here.added()
	}
	return account, nil
}

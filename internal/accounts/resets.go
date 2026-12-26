package accounts

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/mail"
)

var (
	// ErrResetLinkEnded covers used, replaced, expired and made-up links. It doesn't say which.
	ErrResetLinkEnded = errors.New("the reset link doesn't work any more")
	ErrMailNotSetUp   = errors.New("this server can't send email")
	ErrNoAccount      = errors.New("no account has that email")
)

// mailLimit is how long one try may take. The wait for others to be sent comes on top.
const mailLimit = 15 * time.Second

// Sender sends one email. A mail.ErrTemporary means that trying again may help.
type Sender interface {
	Send(ctx context.Context, to, subject, text string) error
}

// SetUpMail lets people ask for reset links by email. publicURL is where people open the page.
// Call it before the first request.
func (s *Service) SetUpMail(sender Sender, publicURL string) {
	s.mail, s.publicURL = sender, publicURL
}

// RequestReset emails a reset link, if the email has an account. It returns before looking for the
// account, so neither the answer nor its timing shows whether there is one.
func (s *Service) RequestReset(ctx context.Context, email, address string) error {
	if s.mail == nil && s.here != nil {
		return ErrAskApp
	} else if s.mail == nil {
		return ErrMailNotSetUp
	}
	email = strings.TrimSpace(email)
	if !validEmail(email) {
		return errInvalidEmail
	}
	// Counted apart from sign-in, so asking for links keeps nobody from signing in.
	if err := s.startAttempt(ctx, mailKey("reset", email), "reset-"+addressKey(address)); err != nil {
		return err
	}
	s.mailing.Go(s.newestReset(email))
	return nil
}

// resetMail is one request on its way.
type resetMail struct {
	giveUp context.CancelFunc
	done   chan struct{} // closed when it's finished or has given up
}

// newestReset takes note of a request and returns the work for it. The work first ends the
// person's older request, so the last email to leave always has the link that works.
func (s *Service) newestReset(email string) func() {
	ctx, giveUp := context.WithCancel(s.mailContext)
	mine, key := &resetMail{giveUp, make(chan struct{})}, strings.ToLower(email)
	s.newestMu.Lock()
	defer s.newestMu.Unlock()
	older := s.newest[key]
	s.newest[key] = mine
	return func() {
		defer close(mine.done)
		defer giveUp()
		if older != nil {
			older.giveUp()
			<-older.done
		}
		err := s.mailReset(ctx, email)
		replaced := ctx.Err() != nil && s.mailContext.Err() == nil
		if err != nil && !errors.Is(err, ErrNoAccount) && !replaced {
			slog.Error("email a reset link", "error", err)
		}
		s.newestMu.Lock()
		defer s.newestMu.Unlock()
		if s.newest[key] == mine {
			delete(s.newest, key)
		}
	}
}

// Wait returns when every email is on its way, or when ctx ends. Call it when no new requests come.
func (s *Service) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.mailing.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for emails: %w", ctx.Err())
	}
}

// mailReset tries a few times. Every try sends the same link, because an email may have arrived
// even if the connection broke before the mail server said so.
func (s *Service) mailReset(ctx context.Context, email string) error {
	ctx, cancel := context.WithTimeout(ctx, s.mailWait) // so emails can't pile up for ever
	defer cancel()
	var account Account
	var code string
	return s.keepTrying(ctx, func(ctx context.Context) (err error) {
		if code == "" {
			if account, code, err = s.CreateReset(ctx, email); err != nil {
				return err
			}
		} else if works, err := s.resetWorks(ctx, code); err != nil || !works {
			return err // someone used or replaced the link during the pause
		}
		return s.sendReset(ctx, account, code)
	})
}

// keepTrying repeats a try that failed for now, with pauses in between.
func (s *Service) keepTrying(ctx context.Context, try func(context.Context) error) error {
	err := s.inMailSlot(ctx, try)
	for _, pause := range s.mailPauses {
		if !errors.Is(err, mail.ErrTemporary) {
			return err
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
			return err
		}
		err = s.inMailSlot(ctx, try)
	}
	return err
}

// inMailSlot waits until few enough emails are being sent, and then does one try.
func (s *Service) inMailSlot(ctx context.Context, try func(context.Context) error) error {
	select {
	case s.mailSlots <- struct{}{}:
		defer func() { <-s.mailSlots }()
	case <-ctx.Done():
		return fmt.Errorf("wait for other emails: %w", ctx.Err())
	}
	ctx, cancel := context.WithTimeout(ctx, mailLimit)
	defer cancel()
	return try(ctx)
}

func (s *Service) sendReset(ctx context.Context, account Account, code string) error {
	// Sent to the account's own address, which may be written differently from what someone typed.
	return s.mail.Send(ctx, account.Email, "Reset your Workngn password", fmt.Sprintf(`Someone asked to reset your Workngn password on this server:

%s

Open this link within 1 hour to choose a new password:

%s

The link works once.

If you didn't ask for it, ignore this email.
Your password stays the same.
`, s.publicURL, ResetLink(s.publicURL, code)))
}

func (s *Service) resetWorks(ctx context.Context, code string) (works bool, err error) {
	err = s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM password_resets WHERE code_hash = $1 AND expires_at > now())",
		hashCode(code)).Scan(&works)
	if err != nil {
		return false, fmt.Errorf("look up reset link: %w", err)
	}
	return works, nil
}

// CreateReset creates a link that works once, for 1 hour, and ends the person's older one.
// The second result is its secret code, which can't be shown again.
func (s *Service) CreateReset(ctx context.Context, email string) (Account, string, error) {
	code := rand.Text() // 26 random characters, far too many to guess
	var account Account
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			WITH person AS (SELECT id, name, email FROM users WHERE email = $1),
			new AS (
				INSERT INTO password_resets (user_id, code_hash, expires_at)
				SELECT id, $2, now() + interval '1 hour' FROM person
				ON CONFLICT (user_id) DO UPDATE SET code_hash = excluded.code_hash, expires_at = excluded.expires_at
			)
			SELECT id::text, name, email FROM person`, strings.TrimSpace(email), hashCode(code)).
			Scan(&account.ID, &account.Name, &account.Email)
		if err != nil {
			return err
		}
		// Their address may be changing right now. This waits for it, and then the link must not go to the old one.
		return tx.QueryRow(ctx, "SELECT id::text FROM users WHERE id = $1 AND email = $2 FOR KEY SHARE", account.ID, account.Email).Scan(&account.ID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, "", ErrNoAccount
	}
	if err != nil {
		return Account{}, "", fmt.Errorf("create reset link: %w", err)
	}
	return account, code, nil
}

// ResetLink is the page where a code is used. Browsers never send the part after the #,
// so the code stays out of server logs and isn't passed on to other websites.
func ResetLink(publicURL, code string) string {
	return publicURL + "/reset-password#" + code
}

// ResetStep is something else that must end when a person's password is reset.
type ResetStep = func(ctx context.Context, tx pgx.Tx, userID string) error

// AlsoOnReset adds a step to every password reset. It runs after the sessions are deleted, and is
// saved together with the new password. Packages that use this one call it when the server starts.
func (s *Service) AlsoOnReset(step ResetStep) { s.onReset = append(s.onReset, step) }

// ResetPassword uses up a link: it changes the password and signs out every device.
func (s *Service) ResetPassword(ctx context.Context, code, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	// Refuse a bad link before the slow hashing. Using it up below checks it again.
	works, err := s.resetWorks(ctx, code)
	if err != nil {
		return err
	}
	if !works {
		return ErrResetLinkEnded
	}
	hash := hashPassword(password)

	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Of two uses at the same moment, the second waits here and then finds nothing.
		var userID, email string
		err := tx.QueryRow(ctx, `
			DELETE FROM password_resets AS r USING users AS u
			WHERE r.code_hash = $1 AND r.expires_at > now() AND u.id = r.user_id AND u.deleted_at IS NULL
			RETURNING u.id::text, u.email`, hashCode(code)).Scan(&userID, &email)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrResetLinkEnded
		}
		if err != nil {
			return err
		}
		// The owner is back, so wrong guesses no longer make them wait. This comes before
		// changing the user, because signing in locks in that order too.
		if _, err := tx.Exec(ctx, "DELETE FROM sign_in_attempts WHERE key = $1", emailKey(email)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE users SET password_hash = $1 WHERE id = $2", hash, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", userID); err != nil {
			return err
		}
		if err := endEmailChange(ctx, tx, userID); err != nil {
			return err
		}
		for _, step := range s.onReset {
			if err := step(ctx, tx, userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("reset password: %w", err)
	}
	return nil
}

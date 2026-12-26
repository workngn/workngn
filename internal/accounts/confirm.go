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
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrEmailLinkEnded covers used, replaced, expired and made-up links, and somebody else's. It doesn't say which.
	ErrEmailLinkEnded = errors.New("the link for the new email address doesn't work any more")
	// ErrNothingWaits means that there is no new address to send a link to again.
	ErrNothingWaits = errors.New("no new email address waits for its link")
)

// WaitingEmail is a new address that counts once its owner has used the link sent there.
type WaitingEmail struct {
	Email     string
	ExpiresAt time.Time
}

// Everything that reads or writes a person's line in email_changes in order to change something locks the person
// first. So asking, confirming, a new password and deleting the account go one after another.

// askToConfirm notes the new address and sends a link to it. The answer is the same if somebody else has the
// address: only whoever opens the link finds out. present is the hash of the password that was checked.
func (s *Service) askToConfirm(ctx context.Context, userID, session, present, email string) (WaitingEmail, error) {
	return s.newEmailLink(ctx, userID, session, func(tx pgx.Tx) (string, error) {
		var same bool
		if err := tx.QueryRow(ctx, "SELECT password_hash IS NOT DISTINCT FROM $2 FROM users WHERE id = $1", userID, present).Scan(&same); err != nil {
			return "", err
		}
		if !same {
			return "", ErrWrongPassword
		}
		return email, nil
	})
}

// SendEmailLinkAgain sends a new link to the address that waits. The one before ends.
func (s *Service) SendEmailLinkAgain(ctx context.Context, session string) (WaitingEmail, error) {
	account, _, err := s.SignedIn(ctx, session)
	if err != nil {
		return WaitingEmail{}, err
	}
	waiting, err := s.EmailWaiting(ctx, account.ID)
	if err != nil {
		return WaitingEmail{}, err
	}
	if waiting == nil {
		return WaitingEmail{}, ErrNothingWaits
	}
	if err := s.countEmailLink(ctx, account.ID, waiting.Email); err != nil {
		return WaitingEmail{}, err
	}
	return s.newEmailLink(ctx, account.ID, session, func(tx pgx.Tx) (string, error) {
		var email string
		err := tx.QueryRow(ctx, "SELECT email FROM email_changes WHERE user_id = $1 AND email = $2 AND expires_at > now()", account.ID, waiting.Email).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNothingWaits
		}
		return email, err
	})
}

// newEmailLink saves a link for the address that choose returns, and sends it.
func (s *Service) newEmailLink(ctx context.Context, userID, session string, choose func(pgx.Tx) (string, error)) (WaitingEmail, error) {
	code := rand.Text() // 26 random characters, far too many to guess
	var waiting WaitingEmail
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockPersonAndSignIn(ctx, tx, userID, session); err != nil {
			return err
		}
		email, err := choose(tx)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO email_changes (user_id, email, code_hash, expires_at) VALUES ($1, $2, $3, now() + interval '1 hour')
			ON CONFLICT (user_id) DO UPDATE SET email = excluded.email, code_hash = excluded.code_hash, expires_at = excluded.expires_at
			RETURNING email, expires_at`, userID, email, hashCode(code)).Scan(&waiting.Email, &waiting.ExpiresAt)
	})
	if err != nil {
		return WaitingEmail{}, fmt.Errorf("save link for a new email address: %w", err)
	}
	s.mailing.Go(func() { s.mailEmailLink(waiting.Email, code) })
	return waiting, nil
}

// lockPersonAndSignIn makes others wait who change how this person signs in, and checks that the sign-in still counts.
func lockPersonAndSignIn(ctx context.Context, tx pgx.Tx, userID, session string) error {
	if _, err := tx.Exec(ctx, "SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE", userID); err != nil {
		return err
	}
	_, err := LockSignIn(ctx, tx, session)
	return err
}

// countEmailLink limits the messages for each account and for each address, so nobody can fill a stranger's inbox.
func (s *Service) countEmailLink(ctx context.Context, userID, email string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := count(ctx, tx, changeEmailKey(userID), freeForEmail); err != nil {
			return err
		}
		return count(ctx, tx, newEmailKey(email), freeForEmail)
	})
}

func newEmailKey(email string) string { return mailKey("new", email) }

// EmailWaiting returns the person's new address that isn't confirmed yet, or nil. If the server can't send email any
// more, nothing waits: a new address counts at once then.
func (s *Service) EmailWaiting(ctx context.Context, userID string) (*WaitingEmail, error) {
	if s.mail == nil {
		return nil, nil
	}
	var waiting WaitingEmail
	err := s.db.QueryRow(ctx, "SELECT email, expires_at FROM email_changes WHERE user_id = $1 AND expires_at > now()", userID).
		Scan(&waiting.Email, &waiting.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read new email address: %w", err)
	}
	return &waiting, nil
}

// GiveUpEmail ends the link and forgets the new address. It's fine if nothing waits.
func (s *Service) GiveUpEmail(ctx context.Context, session string) error {
	account, _, err := s.SignedIn(ctx, session)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockPersonAndSignIn(ctx, tx, account.ID, session); err != nil {
			return err
		}
		return endEmailChange(ctx, tx, account.ID)
	})
	if err != nil {
		return fmt.Errorf("give up new email address: %w", err)
	}
	return nil
}

// ConfirmEmail uses up a link: from now on, the person signs in with the address that it was sent to. They must be
// signed in to the account that asked. Otherwise a typing mistake would give the account to whoever reads that mailbox.
func (s *Service) ConfirmEmail(ctx context.Context, session, code string) (Account, error) {
	account, _, err := s.SignedIn(ctx, session)
	if err != nil {
		return Account{}, err
	}
	old := account.Email
	err = s.changeSignIn(ctx, account.ID, session, func(tx pgx.Tx) (done pgconn.CommandTag, err error) {
		// This comes first. Then the next statement sees what a faster change left.
		if _, err := tx.Exec(ctx, "SELECT FROM users WHERE id = $1 FOR UPDATE", account.ID); err != nil {
			return done, err
		}
		err = tx.QueryRow(ctx, "DELETE FROM email_changes WHERE user_id = $1 AND code_hash = $2 AND expires_at > now() RETURNING email",
			account.ID, hashCode(code)).Scan(&account.Email)
		if errors.Is(err, pgx.ErrNoRows) {
			return done, ErrEmailLinkEnded
		}
		if err != nil {
			return done, err
		}
		return tx.Exec(ctx, "UPDATE users SET email = $1 WHERE id = $2", account.Email, account.ID)
	}, func(tx pgx.Tx) error { return endReset(ctx, tx, account.ID) })
	if isEmailTaken(err) {
		return Account{}, ErrEmailTaken
	}
	if err != nil {
		return Account{}, fmt.Errorf("confirm email: %w", err)
	}
	s.tellOldAddress(old, account.Email)
	return account, nil
}

func isEmailTaken(err error) bool {
	var problem *pgconn.PgError
	return errors.As(err, &problem) && problem.ConstraintName == "users_email_key"
}

func endEmailChange(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, "DELETE FROM email_changes WHERE user_id = $1", userID)
	return err
}

// EmailLink is the page where a code is used. As with ResetLink, the code stays out of server logs.
func EmailLink(publicURL, code string) string {
	return publicURL + "/confirm-email#" + code
}

func (s *Service) mailEmailLink(email, code string) {
	ctx, cancel := context.WithTimeout(s.mailContext, s.mailWait)
	defer cancel()
	err := s.keepTrying(ctx, func(ctx context.Context) error {
		// Someone may have used, replaced or given up the link before this try.
		var works bool
		if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM email_changes WHERE code_hash = $1 AND expires_at > now())",
			hashCode(code)).Scan(&works); err != nil || !works {
			return err
		}
		return s.sendEmailLink(ctx, email, code)
	})
	if err != nil {
		slog.Error("email a link for a new address", "error", err)
	}
}

func (s *Service) sendEmailLink(ctx context.Context, email, code string) error {
	return s.mail.Send(ctx, email, "Confirm your new Workngn email address", fmt.Sprintf(`Someone asked to use this email address for a Workngn account on this server:

%s

If that was you, open this link within 1 hour:

%s

If asked, sign in with your old email address.
Choose "Use the new address" to confirm the change.

The link works once.

If you didn't ask for it, ignore this email.
Nothing changes until you confirm.
`, s.publicURL, EmailLink(s.publicURL, code)))
}

// tellOldAddress sends a message to the address before, if this server can send email and it really is another one.
func (s *Service) tellOldAddress(old, email string) {
	if s.mail != nil && !strings.EqualFold(old, email) {
		s.mailing.Go(func() { s.mailOldAddress(old) })
	}
}

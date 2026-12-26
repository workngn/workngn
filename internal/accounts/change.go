package accounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrEmailRefused doesn't say that somebody else has the address.
	ErrEmailRefused = errors.New("the account can't have this email address")
	ErrNoPassword   = errors.New("the account has only a name, so there is nothing to change yet")
)

// ChangePassword gives the signed-in person a new password, if they know the present one. session is the code of
// the browser that asks. It stays signed in, every other one is signed out, and an open reset link and a new email
// address that waits for its link end. Unlike after a reset, their computers stay connected: here they still knew their password.
func (s *Service) ChangePassword(ctx context.Context, session, current, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	account, present, err := s.confirmChange(ctx, session, current)
	if err != nil {
		return err
	}
	hash := hashPassword(password)
	err = s.changeSignIn(ctx, account.ID, session, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		return tx.Exec(ctx, "UPDATE users SET password_hash = $1 WHERE id = $2 AND password_hash = $3", hash, account.ID, present)
	}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1 AND code_hash <> $2", account.ID, hashCode(session)); err != nil {
			return err
		}
		return endEmailChange(ctx, tx, account.ID)
	})
	if err != nil {
		return fmt.Errorf("change password: %w", err)
	}
	return nil
}

// ChangeEmail lets the signed-in person sign in with another address, if they know their password. If this server
// can send email, the address first waits for its link, see ConfirmEmail. Then the second result says so.
// Otherwise it counts at once. Everybody stays signed in. An open reset link ends with the change, because it went
// to the old address, and that one hears of the change.
func (s *Service) ChangeEmail(ctx context.Context, session, current, email string) (Account, *WaitingEmail, error) {
	email = strings.TrimSpace(email)
	if !validEmail(email) {
		return Account{}, nil, errInvalidEmail
	}
	account, present, err := s.confirmChange(ctx, session, current)
	if err != nil {
		return Account{}, nil, err
	}
	// Also counted with the right password. Otherwise anybody could try long lists of addresses here.
	if err := s.countEmailLink(ctx, account.ID, email); err != nil {
		return Account{}, nil, err
	}
	// Writing the same address in another way needs no link.
	if s.mail != nil && !strings.EqualFold(account.Email, email) {
		waiting, err := s.askToConfirm(ctx, account.ID, session, present, email)
		return account, &waiting, err
	}
	account.Email = email
	err = s.changeSignIn(ctx, account.ID, session, func(tx pgx.Tx) (pgconn.CommandTag, error) {
		return tx.Exec(ctx, "UPDATE users SET email = $1 WHERE id = $2 AND password_hash = $3", email, account.ID, present)
	}, func(tx pgx.Tx) error {
		if err := endEmailChange(ctx, tx, account.ID); err != nil {
			return err
		}
		// Again, for a link that was made for the old address while this waited. See CreateReset.
		return endReset(ctx, tx, account.ID)
	})
	if isEmailTaken(err) {
		return Account{}, nil, ErrEmailRefused
	}
	if err != nil {
		return Account{}, nil, fmt.Errorf("change email: %w", err)
	}
	return account, nil, nil
}

// confirmChange returns who is signed in and the hash of their password, if current is right.
func (s *Service) confirmChange(ctx context.Context, session, current string) (Account, string, error) {
	account, _, err := s.SignedIn(ctx, session)
	if err != nil {
		return Account{}, "", err
	}
	hash, err := s.confirm(ctx, account.ID, current)
	if err != nil {
		return Account{}, "", err
	}
	if hash == nil {
		return Account{}, "", ErrNoPassword
	}
	return account, *hash, nil
}

// changeSignIn saves a change, unless the password changed or the sign-in ended after it was checked. It locks in
// the same order as resetting the password and deleting the account: the link, the person, and then their sign-ins.
func (s *Service) changeSignIn(ctx context.Context, userID, session string, change func(pgx.Tx) (pgconn.CommandTag, error), after func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := endReset(ctx, tx, userID); err != nil {
			return err
		}
		done, err := change(tx)
		if err != nil {
			return err
		}
		if _, err := LockSignIn(ctx, tx, session); err != nil {
			return err
		}
		if done.RowsAffected() == 0 {
			return s.wrongPassword()
		}
		return after(tx)
	})
}

func endReset(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, "DELETE FROM password_resets WHERE user_id = $1", userID)
	return err
}

func changeEmailKey(userID string) string { return "change-email:" + userID }

// mailOldAddress doesn't name the new address, because somebody else may read this mailbox by now.
func (s *Service) mailOldAddress(old string) {
	ctx, cancel := context.WithTimeout(s.mailContext, s.mailWait)
	defer cancel()
	err := s.keepTrying(ctx, func(ctx context.Context) error {
		return s.mail.Send(ctx, old, "Your Workngn email address was changed", fmt.Sprintf(`The email address of your Workngn account was changed. This address doesn't open the account any more:

%s

If you changed it, there is nothing to do. If you didn't, tell the person who runs this server at once. They can help you to get your account back.
`, s.publicURL))
	})
	if err != nil {
		slog.Error("email the old address about a change", "error", err)
	}
}

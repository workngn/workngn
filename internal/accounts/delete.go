package accounts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// DeletedName is what others read in place of the name of somebody who deleted their account.
const DeletedName = "Deleted person"

// ErrWrongName protects an account that has no password from a click by mistake.
var ErrWrongName = errors.New("this isn't the name of the account")

// Leaver is somebody whose account is being deleted.
type Leaver struct {
	ID    string
	Names []string // theirs and earlier ones. "Ana Lopez" comes before "Ana", or her second name would stay
}

// StartDeleting is the first step of deleting the account that is signed in with this session, inside a larger
// change. It ends all sign-ins and returns who it is. Somebody with only a name has typed it. Everybody else has
// given their password to ConfirmPassword. FinishDeleting must follow at the end.
//
// Whoever signs in, joins a workspace or makes one with this account waits from here on, see LockPerson.
func StartDeleting(ctx context.Context, tx pgx.Tx, session, typedName string, confirmed bool) (Leaver, error) {
	account, err := accountOf(ctx, tx, session)
	if err != nil {
		return Leaver{}, err
	}
	// These come before the person, because resetting the password and signing in lock them in that order too.
	if _, err := tx.Exec(ctx, "DELETE FROM password_resets WHERE user_id = $1", account.ID); err != nil {
		return Leaver{}, fmt.Errorf("delete reset link: %w", err)
	}
	// How many emails went to an address stays, see mailKey. CleanUp forgets it.
	keys := []string{"confirm-password:" + account.ID, changeEmailKey(account.ID), codeGuessKey(account.ID), emailKey(account.Email)}
	if _, err := tx.Exec(ctx, "DELETE FROM sign_in_attempts WHERE key IN (SELECT key FROM sign_in_attempts WHERE key = ANY($1) ORDER BY key FOR UPDATE)", keys); err != nil {
		return Leaver{}, fmt.Errorf("delete sign-in attempts: %w", err)
	}
	// New accounts lock the whole table before anything else, so this has to come early too.
	if _, err := tx.Exec(ctx, "LOCK TABLE users IN ROW EXCLUSIVE MODE"); err != nil {
		return Leaver{}, fmt.Errorf("lock accounts: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE", account.ID); err != nil {
		return Leaver{}, fmt.Errorf("lock account: %w", err)
	}
	// While this waited, they may have reset their password or added one, or deleted the account in another tab.
	if account, err = accountOf(ctx, tx, session); err != nil {
		return Leaver{}, err
	}
	if account.Email != "" && !confirmed {
		return Leaver{}, ErrWrongPassword
	}
	if account.Email == "" && strings.TrimSpace(typedName) != account.Name {
		return Leaver{}, ErrWrongName
	}
	var names []string
	if err := tx.QueryRow(ctx, "SELECT name || former_names FROM users WHERE id = $1", account.ID).Scan(&names); err != nil {
		return Leaver{}, fmt.Errorf("read names: %w", err)
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", account.ID); err != nil {
		return Leaver{}, fmt.Errorf("end sign-ins: %w", err)
	}
	if err := endEmailChange(ctx, tx, account.ID); err != nil {
		return Leaver{}, fmt.Errorf("forget new email address: %w", err)
	}
	return Leaver{ID: account.ID, Names: names}, nil
}

// FinishDeleting is the last step. What the person wrote stays, so their line stays too, without a name, an email
// address or a password. Changing the address also keeps out every line that points at the person. One of their
// own requests can hold their place in a workspace and be about to save such a line, so this comes only after
// all of those places are locked.
func FinishDeleting(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, "UPDATE users SET name = $2, former_names = '{}', email = NULL, password_hash = NULL, on_this_computer = false, deleted_at = clock_timestamp() WHERE id = $1", userID, DeletedName)
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	return nil
}

func accountOf(ctx context.Context, tx pgx.Tx, session string) (account Account, err error) {
	err = tx.QueryRow(ctx, "SELECT u.id::text, u.name, coalesce(u.email, '') FROM sessions AS s JOIN users AS u ON u.id = s.user_id WHERE s.code_hash = $1", hashCode(session)).
		Scan(&account.ID, &account.Name, &account.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotSignedIn
	}
	if err != nil {
		return Account{}, fmt.Errorf("read account: %w", err)
	}
	return account, nil
}

// LockPerson makes sure that somebody still has their account, and keeps it until the change is saved. Whatever
// gives a person something new calls it before any other lock. Otherwise it could come after the deletion has looked.
func LockPerson(ctx context.Context, tx pgx.Tx, userID string) error {
	var gone bool
	err := tx.QueryRow(ctx, "SELECT deleted_at IS NOT NULL FROM users WHERE id = $1 FOR SHARE", userID).Scan(&gone)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && gone {
		return ErrNotSignedIn
	}
	if err != nil {
		return fmt.Errorf("lock person: %w", err)
	}
	return nil
}

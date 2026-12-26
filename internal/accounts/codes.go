package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
)

// Codes connect a computer to a workspace. They are short, so guessing must be slow. These counts
// are apart from sign-in: wrong codes keep nobody from signing in, and the other way round.

// CountCodeGuess counts a guess before the code is checked. Call TakeBackCodeGuess if it was right.
// After 5 wrong guesses it returns a TooManyAttemptsError until a wait is over.
func (s *Service) CountCodeGuess(ctx context.Context, userID string) error {
	return s.countAlone(ctx, codeGuessKey(userID), freeForEmail)
}

// CountNewCode counts a new code for a network address. 20 are free. Anyone can ask for a code, so
// a whole IPv6 site counts as one address: it holds 65,536 of the networks that addressKey counts.
func (s *Service) CountNewCode(ctx context.Context, address string) error {
	key := addressKey(address)
	if ip, err := netip.ParseAddr(address); err == nil && ip.Unmap().Is6() {
		site, _ := ip.WithZone("").Prefix(48) // can't fail for IPv6
		key = "address:" + site.String()
	}
	return s.countAlone(ctx, "new-code-"+key, freeForAddress)
}

func (s *Service) countAlone(ctx context.Context, key string, free int) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return count(ctx, tx, key, free) })
}

// TakeBackCodeGuess takes back one right guess, and never the wrong ones. Otherwise a guesser could
// reset the count with a code of their own. The wait before the guess is over, and a right one must
// not start another. So its time goes back by the longest wait, but not by the hour that forgets all.
func (s *Service) TakeBackCodeGuess(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `
		UPDATE sign_in_attempts SET attempts = greatest(attempts - 1, 0),
			last_attempt = least(last_attempt, clock_timestamp() - interval '15 minutes')
		WHERE key = $1`, codeGuessKey(userID))
	if err != nil {
		return fmt.Errorf("take back code guess: %w", err)
	}
	return nil
}

func codeGuessKey(userID string) string { return "code-guess:" + userID }

// LockSignIn returns who is signed in with a browser's code, or ErrNotSignedIn, inside a larger
// change. Signing out and resetting the password wait until that change is saved. If one of them
// is already under way, LockSignIn waits for it. Call it before any other lock in the change.
func LockSignIn(ctx context.Context, tx pgx.Tx, code string) (Account, error) {
	var userID string
	err := tx.QueryRow(ctx, `
		SELECT user_id::text FROM sessions WHERE code_hash = $1 AND last_used_at > $2
		FOR NO KEY UPDATE`, hashCode(code), time.Now().Add(-SessionLength)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotSignedIn
	}
	if err != nil {
		return Account{}, fmt.Errorf("lock session: %w", err)
	}
	account := Account{ID: userID}
	if err := tx.QueryRow(ctx, "SELECT name, coalesce(email, '') FROM users WHERE id = $1", userID).Scan(&account.Name, &account.Email); err != nil {
		return Account{}, fmt.Errorf("read account: %w", err)
	}
	return account, nil
}

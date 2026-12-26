package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// How many attempts are free before each further one has to wait.
const (
	freeForEmail   = 5
	freeForAddress = 20 // higher, because a whole office can share one address
)

// TooManyAttemptsError says how long to wait before the next attempt.
type TooManyAttemptsError struct{ Wait time.Duration }

func (e TooManyAttemptsError) Error() string {
	return fmt.Sprintf("too many attempts, wait %v", e.Wait)
}

// waitSQL is how long to wait once the free attempts are used up: 30 seconds, doubling up to 15 minutes.
const waitSQL = `least(interval '15 minutes', interval '30 seconds' * power(2, least(a.attempts - $2, 10)))`

// startAttempt counts an attempt for the keys of an email and an address, before the attempt is
// made. Counting afterwards would let many guesses at the same moment slip through together.
func (s *Service) startAttempt(ctx context.Context, forEmail, forAddress string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := count(ctx, tx, forEmail, freeForEmail); err != nil {
			return err
		}
		return count(ctx, tx, forAddress, freeForAddress)
	})
}

func count(ctx context.Context, tx pgx.Tx, key string, free int) error {
	// It changes nothing if the wait isn't over yet. An hour without attempts starts again at 1.
	// Attempts at the same moment go one by one. clock_timestamp() is the time when it's this one's
	// turn. now() would be when it started to wait, which is before the last attempt.
	changed, err := tx.Exec(ctx, `
		INSERT INTO sign_in_attempts AS a (key, attempts, last_attempt) VALUES ($1, 1, clock_timestamp())
		ON CONFLICT (key) DO UPDATE SET
			attempts = CASE WHEN a.last_attempt < clock_timestamp() - interval '1 hour' THEN 1 ELSE a.attempts + 1 END,
			last_attempt = clock_timestamp()
		WHERE a.attempts < $2 OR a.last_attempt + `+waitSQL+` <= clock_timestamp()`, key, free)
	if err != nil {
		return fmt.Errorf("count attempt: %w", err)
	}
	if changed.RowsAffected() == 1 {
		return nil
	}
	var seconds float64
	err = tx.QueryRow(ctx, `
		SELECT extract(epoch FROM a.last_attempt + `+waitSQL+` - clock_timestamp())::float8
		FROM sign_in_attempts AS a WHERE key = $1`, key, free).Scan(&seconds)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("read wait: %w", err)
	}
	return TooManyAttemptsError{Wait: max(time.Second, time.Duration(seconds*float64(time.Second)))}
}

// attemptSucceeded forgets the email's attempts, and takes back only this one for the
// address. Otherwise a guesser could reset the count by signing in to their own account.
func attemptSucceeded(ctx context.Context, tx pgx.Tx, email, address string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM sign_in_attempts WHERE key = $1", emailKey(email)); err != nil {
		return fmt.Errorf("forget sign-in attempts: %w", err)
	}
	_, err := tx.Exec(ctx, "UPDATE sign_in_attempts SET attempts = greatest(attempts - 1, 0) WHERE key = $1", addressKey(address))
	if err != nil {
		return fmt.Errorf("take back sign-in attempt: %w", err)
	}
	return nil
}

func emailKey(email string) string { return "email:" + email }

// mailKey counts the emails of one kind to an address. It outlives the account, because the
// limit is for whoever reads that mailbox. So it holds only a hash: no address of a deleted account may stay.
func mailKey(kind, email string) string {
	return fmt.Sprintf("%s-email:%x", kind, hashCode(strings.ToLower(email)))
}

// addressKey treats an IPv6 network as one address, because one visitor usually owns all of it.
func addressKey(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return "address:unknown"
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		network, _ := ip.Prefix(64) // can't fail for IPv6
		return "address:" + network.String()
	}
	return "address:" + ip.String()
}

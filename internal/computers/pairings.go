package computers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/accounts"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/visible"
)

// CodeLength is how long a code works. The yes on the computer must come within it too.
const CodeLength = 10 * time.Minute

var (
	// ErrCodeEnded covers wrong, used, refused and expired codes. It doesn't say which.
	ErrCodeEnded  = errors.New("the code doesn't work")
	ErrUnknownKey = errors.New("no computer has this key")
	ErrKeyUsed    = errors.New("this key was used before")
	ErrBadDetails = errors.New("the computer's name, system or version isn't allowed")
)

// Details is what a computer says about itself.
type Details struct{ Name, System, Version string }

// Start lets a computer ask to be connected, and returns its code. address is where it asks from.
// Anyone may do this. Nothing is connected before a member enters the code and the computer says yes.
func (s *Service) Start(ctx context.Context, key KeyHash, computer Details, address string) (code string, err error) {
	if !allowed(computer.Name) || !allowed(computer.System) || !allowed(computer.Version) {
		return "", ErrBadDetails
	}
	// Someone with many addresses could fill the disk, so the number of codes is limited too. This
	// first look keeps their addresses from filling the list of attempts instead.
	if err := s.roomForCode(ctx, s.db); err != nil {
		return "", err
	}
	if err := s.accounts.CountNewCode(ctx, address); err != nil {
		return "", err
	}
	code = newCode()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// One by one, or many at the same moment would all find room. The number is any fixed one.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1010)"); err != nil {
			return err
		}
		// Nobody will ask about a code that ended without anyone entering it.
		if _, err := tx.Exec(ctx, "DELETE FROM pairings WHERE expires_at <= now() AND user_id IS NULL"); err != nil {
			return err
		}
		if err := s.roomForCode(ctx, tx); err != nil {
			return err
		}
		// Two computers with one key could not be told apart. A computer keeps its key for ever, and
		// a pairing until it is cleaned up.
		added, err := tx.Exec(ctx, `
			INSERT INTO pairings (code_hash, key_hash, name, system, version, expires_at)
			SELECT $1, $2, $3, $4, $5, clock_timestamp() + $6::interval
			WHERE NOT EXISTS (SELECT 1 FROM computers WHERE key_hash = $2)
			ON CONFLICT (key_hash) DO NOTHING`,
			hashCode(code), key[:], computer.Name, computer.System, computer.Version, CodeLength)
		if err == nil && added.RowsAffected() == 0 {
			return ErrKeyUsed
		}
		return err
	})
	if err != nil {
		return "", fmt.Errorf("start pairing: %w", err)
	}
	return code, nil
}

// roomForCode returns a TooManyAttemptsError while too many codes wait. Each ends after 10 minutes.
func (s *Service) roomForCode(ctx context.Context, db querier) error {
	var waiting int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM pairings WHERE expires_at > now()").Scan(&waiting); err != nil {
		return fmt.Errorf("count codes: %w", err)
	}
	if waiting >= s.waitingLimit {
		return accounts.TooManyAttemptsError{Wait: time.Minute}
	}
	return nil
}

// querier is the database, or a step in progress.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// open is a code that this person may still use here: nobody entered it yet, or they did so
// themselves, and the first answer got lost. $1 is the code, $2 the workspace and $3 the person.
const open = `code_hash = $1 AND answer IS NULL AND expires_at > clock_timestamp()
	AND (user_id IS NULL OR (workspace_id = $2 AND user_id = $3))`

// Look says which computer shows a code, so the person can check that it's theirs. It counts as a guess.
func (s *Service) Look(ctx context.Context, workspaceID, userID, code string) (found Details, err error) {
	err = s.guess(ctx, userID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT name, system, version FROM pairings WHERE "+open, hashCode(code), workspaceID, userID).
			Scan(&found.Name, &found.System, &found.Version)
	})
	return found, err
}

// Claim ties a code to this person and workspace for good, and returns the pairing's ID. Now the
// computer asks its question. session is the browser's secret code: someone who is being signed
// out by a password reset at this moment must not get a computer in.
func (s *Service) Claim(ctx context.Context, session, workspaceID, userID, code string) (id string, err error) {
	err = s.guess(ctx, userID, func(tx pgx.Tx) error {
		account, err := accounts.LockSignIn(ctx, tx, session)
		if err != nil {
			return err
		}
		if account.ID != userID {
			return accounts.ErrNotSignedIn
		}
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// Of two people at the same moment, the second waits here and then finds nothing.
		return tx.QueryRow(ctx, "UPDATE pairings SET workspace_id = $2, user_id = $3, email = $4 WHERE "+open+" RETURNING id::text",
			hashCode(code), workspaceID, userID, account.Email).Scan(&id)
	})
	return id, err
}

// guess counts an attempt, then runs it, and takes the count back if the code was right.
func (s *Service) guess(ctx context.Context, userID string, try func(tx pgx.Tx) error) error {
	if err := s.accounts.CountCodeGuess(ctx, userID); err != nil {
		return err
	}
	err := pgx.BeginFunc(ctx, s.db, try)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrCodeEnded
	}
	if err != nil {
		return fmt.Errorf("use code: %w", err)
	}
	return s.accounts.TakeBackCodeGuess(ctx, userID)
}

// State is how a pairing went.
type State string

const (
	Asked State = "asked" // the computer waits for its yes
	Yes   State = "yes"
	No    State = "no"
	Ended State = "ended" // nobody answered in time
)

// State tells the person who entered a code how it went.
func (s *Service) State(ctx context.Context, workspaceID, userID, pairingID string) (state State, err error) {
	var id pgtype.UUID
	if id.Scan(pairingID) != nil {
		return "", ErrCodeEnded // it isn't even an ID
	}
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(answer, CASE WHEN expires_at > now() THEN 'asked' ELSE 'ended' END)
		FROM pairings WHERE id = $1 AND workspace_id = $2 AND user_id = $3`, id, workspaceID, userID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrCodeEnded
	}
	if err != nil {
		return "", fmt.Errorf("read pairing: %w", err)
	}
	return state, nil
}

// Question says who wants to connect the computer, and where. It is empty until someone entered the code.
type Question struct{ Name, Email, Workspace string }

// Question returns what the computer must ask its owner.
func (s *Service) Question(ctx context.Context, key KeyHash) (question Question, err error) {
	var open bool
	err = s.db.QueryRow(ctx, `
		SELECT p.answer IS NULL AND p.expires_at > now(), coalesce(u.name, ''), coalesce(p.email, ''), coalesce(w.name, '')
		FROM pairings AS p LEFT JOIN users AS u ON u.id = p.user_id LEFT JOIN workspaces AS w ON w.id = p.workspace_id
		WHERE p.key_hash = $1`, key[:]).Scan(&open, &question.Name, &question.Email, &question.Workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return Question{}, ErrUnknownKey
	}
	if err != nil {
		return Question{}, fmt.Errorf("read question: %w", err)
	}
	if !open {
		return Question{}, ErrCodeEnded
	}
	return question, nil
}

// Refuse is the computer's no. It ends the code for everyone, whether or not someone entered it.
func (s *Service) Refuse(ctx context.Context, key KeyHash) error {
	var answer string
	err := s.db.QueryRow(ctx, `
		UPDATE pairings SET answer = coalesce(answer, 'no') WHERE key_hash = $1 RETURNING answer`, key[:]).Scan(&answer)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownKey
	}
	if err != nil {
		return fmt.Errorf("refuse pairing: %w", err)
	}
	if answer != "no" {
		return ErrCodeEnded // it already said yes
	}
	return nil
}

// Connected is the result of a yes.
type Connected struct{ Computer, Workspace string }

// Accept is the computer's yes. Only this connects it. A second yes, sent because the first reply
// got lost, gives the same result.
func (s *Service) Accept(ctx context.Context, key KeyHash) (result Connected, err error) {
	// Who entered the code never changes, so it can be read before anything is locked.
	var id string
	var workspaceID, userID *string
	err = s.db.QueryRow(ctx, "SELECT id::text, workspace_id::text, user_id::text FROM pairings WHERE key_hash = $1", key[:]).
		Scan(&id, &workspaceID, &userID)
	if errors.Is(err, pgx.ErrNoRows) { // the pairing may be cleaned up already, but not the computer
		result, err = connected(ctx, s.db, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return Connected{}, ErrUnknownKey
		}
		return result, err
	}
	if err != nil {
		return Connected{}, fmt.Errorf("find pairing: %w", err)
	}
	if userID == nil {
		return Connected{}, ErrCodeEnded // there was no question yet
	}
	err = s.log.Save(ctx, *workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, *workspaceID, *userID); err != nil {
			return err
		}
		var answer *string
		if err := tx.QueryRow(ctx, "SELECT answer FROM pairings WHERE id = $1 FOR UPDATE", id).Scan(&answer); err != nil {
			return err
		}
		if answer == nil {
			if err := s.connect(ctx, tx, id, *workspaceID); err != nil {
				return err
			}
		}
		result, err = connected(ctx, tx, key)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, members.ErrNotFound) {
		return Connected{}, ErrCodeEnded
	}
	if err != nil {
		return Connected{}, fmt.Errorf("connect computer: %w", err)
	}
	return result, nil
}

// connected returns the computer whose key still works, or pgx.ErrNoRows.
func connected(ctx context.Context, db querier, key KeyHash) (result Connected, err error) {
	err = db.QueryRow(ctx, `
		SELECT c.name, w.name FROM computers AS c JOIN workspaces AS w ON w.id = c.workspace_id
		WHERE c.key_hash = $1 AND c.disconnected_at IS NULL`, key[:]).Scan(&result.Computer, &result.Workspace)
	return result, err
}

// connect turns a pairing that Accept has locked into a computer. It returns pgx.ErrNoRows if the
// time is over. That is checked here and not earlier, because the yes may have waited for a lock.
func (s *Service) connect(ctx context.Context, tx pgx.Tx, pairingID, workspaceID string) error {
	var computerID string
	err := tx.QueryRow(ctx, `
		WITH accepted AS (
			UPDATE pairings SET answer = 'yes' WHERE id = $1 AND expires_at > clock_timestamp()
			RETURNING workspace_id, user_id, name, system, version, key_hash
		)
		INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
		SELECT workspace_id, user_id, name, system, version, key_hash FROM accepted RETURNING id::text`, pairingID).Scan(&computerID)
	if err != nil {
		return err
	}
	_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ComputersChanged})
	return err
}

// alphabet has no vowels, so a code never spells a word. It has no digits either: 0 and O look alike.
const alphabet = "BCDFGHJKLMNPQRSTVWXZ"

// newCode returns something like "BKTM-WRZD". There are about 25 billion codes.
func newCode() string {
	var code strings.Builder
	random := make([]byte, 1)
	for code.Len() < 9 {
		if code.Len() == 4 {
			code.WriteByte('-')
		}
		rand.Read(random) // never fails
		// 240 is a multiple of 20. Without this, the first 16 letters would come more often.
		if random[0] < 240 {
			code.WriteByte(alphabet[random[0]%20])
		}
	}
	return code.String()
}

// hashCode ignores small letters, spaces and dashes. The code is short, so someone with a copy of
// the database could work it out from its hash. The 10 minutes and the yes are the real protection.
func hashCode(code string) []byte {
	code = strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, code)
	hash := sha256.Sum256([]byte(code))
	return hash[:]
}

// allowed also refuses characters that can't be seen, because this text is shown to other people.
func allowed(text string) bool {
	return text != "" && utf8.RuneCountInString(text) <= 80 && visible.Text(text) == text
}

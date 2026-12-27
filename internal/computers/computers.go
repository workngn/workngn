// Package computers connects people's own computers to a workspace, where coding agents will work.
//
// Every change locks in this order: sign-in, member, pairing, computers by ID, and the workspace's
// counter last. A change skips what it doesn't need, and never goes back.
package computers

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/events"
)

// Service does the work. Create it with New.
type Service struct {
	db  *pgxpool.Pool
	log interface {
		Save(context.Context, string, func(pgx.Tx) error) error
	}
	accounts *accounts.Service

	waitingLimit int // for the codes of all computers together

	mu      sync.Mutex
	closing map[string]*Connection // offline, waiting for the change to be saved
	open    map[string]*Connection // the computers that are online, by ID
}

// New returns a Service. From now on, resetting a password also disconnects the person's computers.
func New(db *pgxpool.Pool, log *events.Log, accounts *accounts.Service) *Service {
	accounts.AlsoOnReset(DisconnectPerson)
	return &Service{db: db, log: log, accounts: accounts, waitingLimit: 10_000, open: map[string]*Connection{}}
}

// KeyHash stands for a computer's secret key. The key itself never gets further than HashKey, so
// it can't end up in a log or in the database.
type KeyHash [sha256.Size]byte

// HashKey can be fast, because nobody can guess a random key.
func HashKey(key string) KeyHash { return sha256.Sum256([]byte(key)) }

// Computer is a computer as everyone in its workspace sees it.
type Computer struct {
	ID, Name, System   string
	OwnerID, OwnerName string
	Version            string // of its runner, only for us. Others see at most its channel
	LastSeenAt         time.Time
	Disconnected       bool   // for good. It needs a new code
	Online             bool   `db:"-"`
	Tools              *Tools `db:"-"` // nil if it never looked, or is disconnected
}

// List returns every computer that was ever connected to a workspace. Disconnected ones come last.
func (s *Service) List(ctx context.Context, workspaceID string) ([]Computer, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT c.id::text, c.name, c.system, c.version, u.id::text, u.name, c.last_seen_at, c.disconnected_at IS NOT NULL,
			t.git, t.git_version, t.checked_at, (SELECT jsonb_agg(jsonb_build_object('Tool', o.tool, 'State', o.state, 'Version', o.version, 'Key', o.key, 'Connected', o.connected) ORDER BY o.tool)
				FROM computer_coding_tools AS o WHERE o.computer_id = t.computer_id)
		FROM computers AS c JOIN users AS u ON u.id = c.user_id
		LEFT JOIN computer_tools AS t ON t.computer_id = c.id AND c.disconnected_at IS NULL
		WHERE c.workspace_id = $1
		ORDER BY c.disconnected_at IS NOT NULL, lower(c.name), c.id`, workspaceID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Computer, err error) {
		var git, gitVersion *string
		var at *time.Time
		var coding []Tool
		err = row.Scan(&c.ID, &c.Name, &c.System, &c.Version, &c.OwnerID, &c.OwnerName, &c.LastSeenAt, &c.Disconnected, &git, &gitVersion, &at, &coding)
		if err == nil && git != nil {
			c.Tools = &Tools{Git: *git, GitVersion: *gitVersion, Coding: coding, CheckedAt: *at}
		}
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("list computers: %w", err)
	}
	for i := range list {
		list[i].Online = s.IsOpen(list[i].ID) && !list[i].Disconnected
	}
	return list, nil
}

// IsOpen says whether a computer has an open connection. One that was just disconnected may still
// have it for a moment, so whoever asks must look at that too.
func (s *Service) IsOpen(computerID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open[computerID] != nil
}

// CleanUp deletes pairings an hour after their end. Until then, the page can ask how one went.
func (s *Service) CleanUp(ctx context.Context) error {
	if _, err := s.db.Exec(ctx, "DELETE FROM pairings WHERE expires_at < now() - interval '1 hour'"); err != nil {
		return fmt.Errorf("delete old pairings: %w", err)
	}
	return nil
}

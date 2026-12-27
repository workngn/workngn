package computers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/members"
)

// ErrDisconnected means that the computer's key worked once, but never will again.
var ErrDisconnected = errors.New("this computer was disconnected")

// ErrNotMember is the ErrDisconnected of a computer whose owner isn't in the workspace any more.
var ErrNotMember = fmt.Errorf("%w: its owner isn't in the workspace any more", ErrDisconnected)

// Which computers are online is known only from their open connections, and never stored. After a
// restart, the server can't believe that one is online when it isn't.
//
// Every change first updates that knowledge and then records an event. So a page that loads the
// list because of the event always sees the new state.

// Known is a computer whose key works.
type Known struct{ ID, WorkspaceID, userID string }

// Overlapping connections share the order of writes for just this computer.
type presence struct {
	sync.Mutex
	announced bool
}

// Connection is a computer's place among those that are online. Close it at the end.
type Connection struct {
	Known
	service *Service
	state   *presence
	left    time.Time
	over    chan struct{}
	check   chan struct{} // holds something while the computer must be asked to look again
}

// TakenOver is closed when the same computer connects again. Then this connection must end.
func (c *Connection) TakenOver() <-chan struct{} { return c.over }

// LookAgain gets something when the owner wants the computer to look for its programs again.
func (c *Connection) LookAgain() <-chan struct{} { return c.check }

// Find returns the computer with this key.
func (s *Service) Find(ctx context.Context, key KeyHash) (computer Known, err error) {
	var works, member bool
	// A removal disconnects the person's computers. The look at the member is a second safety.
	err = s.db.QueryRow(ctx, `
		SELECT c.id::text, c.workspace_id::text, c.user_id::text, c.disconnected_at IS NULL, m.removed_at IS NULL
		FROM computers AS c JOIN members AS m USING (workspace_id, user_id)
		WHERE c.key_hash = $1`, key[:]).Scan(&computer.ID, &computer.WorkspaceID, &computer.userID, &works, &member)
	if errors.Is(err, pgx.ErrNoRows) {
		return Known{}, ErrUnknownKey
	}
	if err != nil {
		return Known{}, fmt.Errorf("find computer: %w", err)
	}
	if !member {
		return Known{}, ErrNotMember
	}
	if !works {
		return Known{}, ErrDisconnected
	}
	return computer, nil
}

// GoOnline puts a computer among those that are online, and takes the place of its older
// connection. It returns ErrDisconnected if the computer was disconnected a moment ago.
// If it returns a connection, close that at the end, also after an error: the older connection may
// have ended without a word, so someone has to say that the computer is offline.
func (s *Service) GoOnline(ctx context.Context, computer Known, today Details) (*Connection, error) {
	if !allowed(today.Name) || !allowed(today.System) || !allowed(today.Version) {
		return nil, ErrBadDetails
	}
	connection := &Connection{Known: computer, service: s, over: make(chan struct{}), check: make(chan struct{}, 1)}
	s.mu.Lock()
	older := s.open[computer.ID]
	if older == nil {
		older = s.closing[computer.ID]
		delete(s.closing, computer.ID)
	}
	if older != nil {
		close(older.over)
		connection.state = older.state
	} else {
		connection.state = new(presence)
	}
	s.open[computer.ID] = connection
	s.mu.Unlock()

	state := connection.state
	state.Lock()
	defer state.Unlock()
	announced := state.announced
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		_, err := members.Lock(ctx, tx, computer.WorkspaceID, computer.userID)
		if errors.Is(err, members.ErrNotFound) {
			return ErrNotMember
		}
		if err != nil {
			return err
		}
		if connection.superseded() {
			return lockConnected(ctx, tx, computer.ID)
		}
		changed, err := tx.Exec(ctx, `
			UPDATE computers SET name = $2, system = $3, version = $4, last_seen_at = clock_timestamp()
			WHERE id = $1 AND disconnected_at IS NULL`, computer.ID, today.Name, today.System, today.Version)
		if err != nil {
			return err
		}
		if changed.RowsAffected() == 0 {
			return ErrDisconnected
		}
		if announced {
			return nil
		}
		announced = true
		return recordComputers(ctx, tx, computer.WorkspaceID)
	})
	if err != nil {
		connection.leave()
		return connection, fmt.Errorf("go online: %w", err)
	}
	state.announced = announced
	return connection, nil
}

func (c *Connection) superseded() bool {
	select {
	case <-c.over:
		return true
	default:
		return false
	}
}

// leave remembers which connection may retry the offline notice. Hold state while calling it.
func (c *Connection) leave() bool {
	s := c.service
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[c.ID] == c {
		delete(s.open, c.ID)
		if c.state.announced {
			c.left = time.Now()
			if s.closing == nil {
				s.closing = make(map[string]*Connection)
			}
			s.closing[c.ID] = c
			// Whoever loads the page now sees it offline. So a newer connection has to tell them.
			c.state.announced = false
		}
	}
	return s.closing[c.ID] == c
}

// Close marks the computer as offline, unless a newer connection took over. If it returns an error,
// the computer is offline, but open pages don't know yet. Then call it again.
func (c *Connection) Close(ctx context.Context) error {
	if c.superseded() {
		return nil
	}
	c.state.Lock()
	defer c.state.Unlock()
	if !c.leave() {
		return nil
	}
	offline := false
	err := c.service.log.Save(ctx, c.WorkspaceID, func(tx pgx.Tx) error {
		changed, err := tx.Exec(ctx, "UPDATE computers SET last_seen_at = $2 WHERE id = $1 AND disconnected_at IS NULL", c.ID, c.left)
		if err != nil || changed.RowsAffected() == 0 { // disconnecting has already recorded its own event
			return err
		}
		offline = true
		return recordComputers(ctx, tx, c.WorkspaceID)
	})
	if err != nil {
		return fmt.Errorf("go offline: %w", err)
	}
	s := c.service
	s.mu.Lock()
	if s.closing[c.ID] == c {
		delete(s.closing, c.ID)
	}
	s.mu.Unlock()
	if offline {
		slog.Info("computer offline")
	}
	return nil
}

// Check returns ErrDisconnected if the computer's key no longer works. foldersRemoved means that an
// approval was taken back on the page, and the computer hasn't done the same yet.
func (c *Connection) Check(ctx context.Context) (foldersRemoved bool, err error) {
	var works, member bool
	err = c.service.db.QueryRow(ctx, `
		SELECT c.disconnected_at IS NULL, m.removed_at IS NULL,
			EXISTS (SELECT 1 FROM approved_folders AS f WHERE f.computer_id = c.id AND f.removed_at IS NOT NULL)
		FROM computers AS c JOIN members AS m USING (workspace_id, user_id) WHERE c.id = $1`, c.ID).Scan(&works, &member, &foldersRemoved)
	if err != nil {
		return false, fmt.Errorf("check computer: %w", err)
	}
	if !member {
		return false, ErrNotMember
	}
	if !works {
		return false, ErrDisconnected
	}
	return foldersRemoved, nil
}

// Seen saves that the computer is still there. If the server is killed, the page then shows a time
// that is about right, and not the one when the computer connected.
func (c *Connection) Seen(ctx context.Context) error {
	c.state.Lock()
	defer c.state.Unlock()
	if c.superseded() || !c.left.IsZero() {
		return nil
	}
	if _, err := c.service.db.Exec(ctx, "UPDATE computers SET last_seen_at = clock_timestamp() WHERE id = $1 AND disconnected_at IS NULL", c.ID); err != nil {
		return fmt.Errorf("save when a computer was seen: %w", err)
	}
	return nil
}

package computers

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/members"
)

// A computer looks by itself whether the programs for agents are there. The server only shows the answer.

var (
	ErrBadTools     = errors.New("this isn't an answer about programs")
	ErrOffline      = errors.New("this computer is offline")
	ErrNotYourCheck = errors.New("only the owner of a computer can make it look again")
)

// Tools is what a computer found.
type Tools struct {
	Git        string // one of the words below
	GitVersion string // only if it is tooOld
	Coding     []Tool
	CheckedAt  time.Time
}

// Tool is a coding tool on a computer.
type Tool struct {
	Tool, State string // two of the words below
	Version     string // only if it is ready or tooOld
	Key         string // whether there is an API key, never the key
	Connected   *bool  // whether the owner lets agents use it there. Nil if the computer doesn't say it
}

var (
	gitStates  = []string{"ready", "missing", "tooOld", "unknown"}
	toolNames  = []string{"claude", "codex", "opencode", "kimi"}
	toolStates = []string{"ready", "missing", "tooOld", "needsPackages", "unsupported", "unknown", "found"}
	keyStates  = []string{"there", "missing", "unknown", "unsupported"}
	gitVersion = regexp.MustCompile(`^\d{1,6}\.\d{1,6}(\.\d{1,6})?$`)
	version    = regexp.MustCompile(`^\d{1,6}\.\d{1,6}\.\d{1,6}$`)
)

func (f Tools) good() bool {
	seen := map[string]bool{}
	for _, one := range f.Coding {
		hasVersion := one.State == "ready" || one.State == "tooOld"
		if seen[one.Tool] || !slices.Contains(toolNames, one.Tool) || !slices.Contains(toolStates, one.State) || !slices.Contains(keyStates, one.Key) ||
			hasVersion != version.MatchString(one.Version) || !hasVersion && one.Version != "" {
			return false
		}
		seen[one.Tool] = true
	}
	old := f.Git == "tooOld"
	if old != gitVersion.MatchString(f.GitVersion) || !old && f.GitVersion != "" {
		return false
	}
	return slices.Contains(gitStates, f.Git) && seen["claude"] // every runner knows this one
}

// SaveTools saves what a computer found, with the time of now. It takes nothing but the words above and a
// version, so nothing private can get into the database.
func (s *Service) SaveTools(ctx context.Context, computer Known, found Tools) error {
	if !found.good() {
		return ErrBadTools
	}
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		_, err := members.Lock(ctx, tx, computer.WorkspaceID, computer.userID)
		if errors.Is(err, members.ErrNotFound) {
			return ErrDisconnected
		}
		if err != nil {
			return err
		}
		if err := lockConnected(ctx, tx, computer.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO computer_tools (computer_id, git, git_version, checked_at) VALUES ($1, $2, $3, clock_timestamp())
			ON CONFLICT (computer_id) DO UPDATE SET git = $2, git_version = $3, checked_at = clock_timestamp()`, computer.ID, found.Git, found.GitVersion)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM computer_coding_tools WHERE computer_id = $1", computer.ID); err != nil {
			return err
		}
		for _, one := range found.Coding {
			_, err := tx.Exec(ctx, "INSERT INTO computer_coding_tools (computer_id, tool, state, version, key, connected) VALUES ($1, $2, $3, $4, $5, $6)",
				computer.ID, one.Tool, one.State, one.Version, one.Key, one.Connected)
			if err != nil {
				return err
			}
		}
		return recordComputers(ctx, tx, computer.WorkspaceID)
	})
	if err != nil {
		return fmt.Errorf("save what a computer found: %w", err)
	}
	return nil
}

// AskToCheck makes an online computer look again. Only its owner may do this, because it starts programs
// there. The answer comes later, through SaveTools.
func (s *Service) AskToCheck(ctx context.Context, workspaceID, userID, computerID string) error {
	var id pgtype.UUID
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		if id.Scan(computerID) != nil {
			return ErrNoComputer // it isn't even an ID
		}
		var mine, connected bool
		err := tx.QueryRow(ctx, "SELECT user_id = $3, disconnected_at IS NULL FROM computers WHERE id = $1 AND workspace_id = $2", id, workspaceID, userID).Scan(&mine, &connected)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNoComputer
		case err != nil:
			return err
		case !mine:
			return ErrNotYourCheck
		case !connected:
			return ErrOffline
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("ask a computer to look again: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	open := s.open[id.String()]
	if open == nil {
		return ErrOffline
	}
	select {
	case open.check <- struct{}{}:
	default: // it is about to be asked anyway
	}
	return nil
}

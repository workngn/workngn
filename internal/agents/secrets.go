package agents

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/members"
	"workbench/internal/secrets"
)

// A secret is something that an agent may use at one website, such as a key to publish packages. Its
// owner enters it, and nobody can read it again. It belongs to the agent on its computer of now:
// archiving or moving the agent, disconnecting the computer and removing the owner delete it in the
// same step. So someone with a stolen session can't get it by moving the agent.
//
// This is off, because no computer can use a secret yet: the server never calls KeepSecrets.

var (
	ErrNoSecrets         = errors.New("this server keeps no secrets for agents")
	ErrInvalidSecretName = errors.New("the name of a secret has capital letters, digits and underscores")
	ErrInvalidWebsite    = errors.New("this isn't the name of one website")
	ErrInvalidSecret     = errors.New("a secret is one line with 8 to 4,000 characters, and at least 6 of them aren't spaces")
	ErrSecretTaken       = errors.New("this agent already has a secret with that name")
	ErrNoSuchSecret      = errors.New("this agent has no such secret")
	ErrTooManySecrets    = errors.New("this agent has 20 secrets")
)

const secretsLimit = 20 // for one agent

var (
	secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,99}$`)
	website    = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)
)

// Secret is what its owner sees of a secret. The value isn't in it.
type Secret struct {
	Name, Website string
	ChangedAt     time.Time
	Readable      bool // false if SECRETS_KEY has changed. Then the owner must enter it again
}

// NewSecret is what a person enters.
type NewSecret struct {
	Name, Website string
	Value         secrets.Text
}

// KeepSecrets turns secrets on. Call it before the first request.
func (s *Service) KeepSecrets(box *secrets.Box) { s.box = box }

// KeepsSecrets says whether agents can have secrets here.
func (s *Service) KeepsSecrets() bool { return s.box != nil }

// Secrets returns the secrets of a person's own agent, sorted by name.
func (s *Service) Secrets(ctx context.Context, workspaceID, userID, agentID string) ([]Secret, error) {
	return s.withSecrets(ctx, workspaceID, userID, agentID, func(pgx.Tx, Agent) error { return nil })
}

// AddSecret gives the person's agent a new secret. It never replaces one, because nobody could see
// what was lost.
func (s *Service) AddSecret(ctx context.Context, workspaceID, userID, agentID string, entered NewSecret) ([]Secret, error) {
	name, site := strings.TrimSpace(entered.Name), strings.ToLower(strings.TrimSpace(entered.Website))
	if !secretName.MatchString(name) {
		return nil, ErrInvalidSecretName
	}
	if len(site) > 200 || !website.MatchString(site) {
		return nil, ErrInvalidWebsite
	}
	value, err := cleanSecret(entered.Value)
	if err != nil {
		return nil, err
	}
	return s.withSecrets(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agent Agent) error {
		if agent.Archived {
			return ErrArchived
		}
		if _, err := lockComputer(ctx, tx, workspaceID, userID, agent.ComputerID); err != nil {
			return err
		}
		var has int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM agent_secrets WHERE agent_id = $1 AND name <> $2", agent.ID, name).Scan(&has); err != nil {
			return err
		}
		if has >= secretsLimit {
			return ErrTooManySecrets
		}
		sealed, err := s.box.Seal(secretPlace(workspaceID, agent, name, site), value)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO agent_secrets (workspace_id, agent_id, computer_id, name, website, sealed)
			VALUES ($1, $2, $3, $4, $5, $6)`, workspaceID, agent.ID, agent.ComputerID, name, site, sealed)
		var problem *pgconn.PgError
		if errors.As(err, &problem) && problem.ConstraintName == "agent_secrets_pkey" {
			return ErrSecretTaken
		}
		return err
	})
}

// ReplaceSecret puts a new value in the place of an old one. The website stays, so a value can't go
// to another one by mistake.
func (s *Service) ReplaceSecret(ctx context.Context, workspaceID, userID, agentID, name string, value secrets.Text) ([]Secret, error) {
	value, err := cleanSecret(value)
	if err != nil {
		return nil, err
	}
	return s.withSecrets(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agent Agent) error {
		// Whoever takes the secret away holds its line. So this either comes first, or finds nothing.
		var site string
		err := tx.QueryRow(ctx, "SELECT website FROM agent_secrets WHERE agent_id = $1 AND name = $2 FOR UPDATE", agent.ID, name).Scan(&site)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSuchSecret
		}
		if err != nil {
			return err
		}
		sealed, err := s.box.Seal(secretPlace(workspaceID, agent, name, site), value)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE agent_secrets SET sealed = $3, changed_at = clock_timestamp() WHERE agent_id = $1 AND name = $2", agent.ID, name, sealed)
		return err
	})
}

// DeleteSecret also succeeds if the secret was already gone.
func (s *Service) DeleteSecret(ctx context.Context, workspaceID, userID, agentID, name string) ([]Secret, error) {
	return s.withSecrets(ctx, workspaceID, userID, agentID, func(tx pgx.Tx, agent Agent) error {
		_, err := tx.Exec(ctx, "DELETE FROM agent_secrets WHERE agent_id = $1 AND name = $2", agent.ID, name)
		return err
	})
}

// SecretForRun opens a secret for the computer of a run. Call it only after runs.FetchSecret said that this
// computer may have it. Without an error, ok is false if the agent has lost it in the meantime.
func (s *Service) SecretForRun(ctx context.Context, workspaceID, agentID, computerID, name, website string) (value secrets.Text, ok bool, err error) {
	if s.box == nil {
		return secrets.Text{}, false, ErrNoSecrets
	}
	var sealed []byte
	err = s.db.QueryRow(ctx, `
		SELECT sealed FROM agent_secrets WHERE workspace_id = $1 AND agent_id = $2 AND computer_id = $3 AND name = $4 AND website = $5`,
		workspaceID, agentID, computerID, name, website).Scan(&sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return secrets.Text{}, false, nil
	}
	if err == nil {
		value, err = s.box.Open(secretPlace(workspaceID, Agent{ID: agentID, ComputerID: computerID}, name, website), sealed)
	}
	if err != nil {
		return secrets.Text{}, false, fmt.Errorf("open a secret for a run: %w", err)
	}
	return value, true, nil
}

// withSecrets runs one change to the secrets of a person's own agent, and returns what it has
// afterwards. It records no event, so nobody else hears about secrets.
func (s *Service) withSecrets(ctx context.Context, workspaceID, userID, agentID string, change func(tx pgx.Tx, agent Agent) error) ([]Secret, error) {
	if s.box == nil {
		return nil, ErrNoSecrets
	}
	var list []Secret
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		agent, err := findMine(ctx, tx, workspaceID, userID, agentID)
		if err != nil {
			return err
		}
		if err := change(tx, agent); err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, "SELECT name, website, changed_at, sealed FROM agent_secrets WHERE agent_id = $1 ORDER BY name", agent.ID) // ForEachRow reports the error
		var one Secret
		var sealed []byte
		_, err = pgx.ForEachRow(rows, []any{&one.Name, &one.Website, &one.ChangedAt, &sealed}, func() error {
			_, problem := s.box.Open(secretPlace(workspaceID, agent, one.Name, one.Website), sealed)
			one.Readable = problem == nil
			list = append(list, one)
			return nil
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("secrets of an agent: %w", err)
	}
	return list, nil
}

// forgetSecrets deletes all secrets of an agent. It is a step of whatever takes the agent away from
// its owner or its computer. Package computers does the same for all agents of a computer, and also
// locks the lines in this order.
func forgetSecrets(ctx context.Context, tx pgx.Tx, agentID string) error {
	_, err := tx.Exec(ctx, `
		DELETE FROM agent_secrets WHERE (agent_id, name) IN (
			SELECT agent_id, name FROM agent_secrets WHERE agent_id = $1 ORDER BY agent_id, name FOR UPDATE)`, agentID)
	if err != nil {
		return fmt.Errorf("delete an agent's secrets: %w", err)
	}
	return nil
}

// secretPlace ties a secret to its line. So nobody who can only change the database can give it to
// another agent or computer, or have it sent to another website.
func secretPlace(workspaceID string, agent Agent, name, website string) secrets.Place {
	return secrets.At("agent secret", workspaceID, agent.ID, agent.ComputerID, name, website)
}

// cleanSecret also refuses short values and several lines, because what hides a secret in an agent's
// answers could miss those. It doesn't count spaces, see squeeze in internal/runner/tool.
func cleanSecret(value secrets.Text) (secrets.Text, error) {
	text := strings.TrimSpace(value.Reveal())
	length := utf8.RuneCountInString(text)
	if length < 8 || length > 4000 || utf8.RuneCountInString(strings.ReplaceAll(text, " ", "")) < 6 || strings.ContainsFunc(text, func(letter rune) bool {
		return unicode.IsControl(letter) || unicode.In(letter, unicode.Cf, unicode.Zl, unicode.Zp)
	}) {
		return secrets.Text{}, ErrInvalidSecret
	}
	return secrets.NewText(text), nil
}

package runs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
)

// Secret is one that a run's agent may use at one website. The starter said yes to it. Only package agents
// knows the value.
type Secret struct {
	Name, Website string
	TakenAway     bool `json:",omitempty"` // before the run's computer fetched it, so the agent never got it
}

// secretsFor returns what an agent has now, if this person owns it. A run that somebody else starts gets no
// secrets, because its starter could use them through the agent.
func secretsFor(ctx context.Context, tx pgx.Tx, agentID, personID string) ([]Secret, error) {
	return readSecrets(ctx, tx, `SELECT s.name, s.website, false FROM agent_secrets AS s JOIN agents AS a ON a.id = s.agent_id
		WHERE s.agent_id = $1 AND a.owner_id = $2 ORDER BY s.name`, agentID, personID)
}

// secretsOf returns what a run's yes was about.
func secretsOf(ctx context.Context, db querier, runID string) ([]Secret, error) {
	return readSecrets(ctx, db, "SELECT name, website, taken_away AND fetched_at IS NULL FROM run_secrets WHERE run_id = $1 ORDER BY name", runID)
}

func readSecrets(ctx context.Context, db querier, sql string, args ...any) ([]Secret, error) {
	rows, _ := db.Query(ctx, sql, args...) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Secret])
	if err != nil {
		return nil, fmt.Errorf("read the names of an agent's secrets: %w", err)
	}
	return list, nil
}

func saveSecrets(ctx context.Context, tx pgx.Tx, workspaceID, runID string, list []Secret) error {
	for _, one := range list {
		if _, err := tx.Exec(ctx, "INSERT INTO run_secrets (workspace_id, run_id, name, website) VALUES ($1, $2, $3, $4)", workspaceID, runID, one.Name, one.Website); err != nil {
			return fmt.Errorf("save the names of a run's secrets: %w", err)
		}
	}
	return nil
}

// FetchSecret is the question of a computer that is about to start a run's agent. It says whose secret the
// computer may have now, and for which website. The agent is empty if its owner has taken the secret away
// since the yes, or gave its name to another website. Both are noted in the run. No other computer gets an
// answer, and neither does this one once the run is over or shall stop.
func (s *Service) FetchSecret(ctx context.Context, computer computers.Known, runID, name string) (agentID, website string, err error) {
	run, ok := uuid(runID)
	if !ok {
		return "", "", ErrNotFound
	}
	const has = `EXISTS (SELECT 1 FROM agent_secrets AS g WHERE g.agent_id = runs.agent_id AND g.computer_id = runs.computer_id
		AND g.name = k.name AND g.website = k.website)`
	err = s.db.QueryRow(ctx, `
		UPDATE run_secrets AS k SET taken_away = NOT `+has+`, fetched_at = CASE WHEN `+has+` THEN coalesce(k.fetched_at, clock_timestamp()) ELSE k.fetched_at END
		FROM runs WHERE runs.id = k.run_id AND k.run_id = $1 AND k.name = $2 AND runs.computer_id = $3 AND runs.state = 'working' AND runs.stop_asked_at IS NULL
		RETURNING CASE WHEN k.taken_away THEN '' ELSE runs.agent_id::text END, k.website`, run, name, computer.ID).Scan(&agentID, &website)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("fetch a secret for a run: %w", err)
	}
	return agentID, website, nil
}

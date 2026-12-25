package runs

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
)

// Skill is one version of a skill that an agent gets with a run. The agent's owner has accepted it.
type Skill struct {
	ID          string
	Name        string
	Description string // when to use it
	Number      int    // the version
	TakenAway   bool   `json:",omitempty"` // before the run's computer fetched it, so the agent never got it
}

// skillsFor returns what an agent has now. Starting a run locks the agent, and so does its owner's yes to a
// version. So nothing changes between this and saving it.
func skillsFor(ctx context.Context, tx pgx.Tx, agentID string) ([]Skill, error) {
	return readSkills(ctx, tx, "SELECT skill_id, number, false FROM agent_skills WHERE agent_id = $1", agentID)
}

// skillsOf returns what a run's yes was about.
func skillsOf(ctx context.Context, db querier, runID string) ([]Skill, error) {
	return readSkills(ctx, db, "SELECT skill_id, number, taken_away AND fetched_at IS NULL FROM run_skills WHERE run_id = $1", runID)
}

func readSkills(ctx context.Context, db querier, chosen string, args ...any) ([]Skill, error) {
	rows, _ := db.Query(ctx, `
		SELECT s.id::text, s.name, v.description, v.number, c.taken_away FROM (`+chosen+`) AS c (skill_id, number, taken_away)
		JOIN skills AS s ON s.id = c.skill_id JOIN skill_versions AS v ON v.skill_id = c.skill_id AND v.number = c.number
		ORDER BY s.name`, args...) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Skill])
	if err != nil {
		return nil, fmt.Errorf("read the skills of an agent: %w", err)
	}
	return list, nil
}

func saveSkills(ctx context.Context, tx pgx.Tx, workspaceID, runID string, list []Skill) error {
	for _, one := range list {
		if _, err := tx.Exec(ctx, "INSERT INTO run_skills (workspace_id, run_id, skill_id, number) VALUES ($1, $2, $3, $4)", workspaceID, runID, one.ID, one.Number); err != nil {
			return fmt.Errorf("save the skills of a run: %w", err)
		}
	}
	return nil
}

// FetchSkill is the question of a computer that is about to start a run's agent. It returns the version that
// the yes was about, or 0 if the agent's owner has taken the skill away since. Both are noted in the run. No
// other computer gets an answer, and neither does this one once the run is over.
func (s *Service) FetchSkill(ctx context.Context, computer computers.Known, runID, skillID string) (number int, err error) {
	run, ok := uuid(runID)
	skill, fine := uuid(skillID)
	if !ok || !fine {
		return 0, ErrNotFound
	}
	const has = "EXISTS (SELECT 1 FROM agent_skills AS g WHERE g.agent_id = runs.agent_id AND g.skill_id = k.skill_id)"
	err = s.db.QueryRow(ctx, `
		UPDATE run_skills AS k SET taken_away = NOT `+has+`, fetched_at = CASE WHEN `+has+` THEN coalesce(k.fetched_at, clock_timestamp()) ELSE k.fetched_at END
		FROM runs WHERE runs.id = k.run_id AND k.run_id = $1 AND k.skill_id = $2 AND runs.computer_id = $3 AND runs.state = 'working' AND runs.stop_asked_at IS NULL
		RETURNING CASE WHEN k.taken_away THEN 0 ELSE k.number END`, run, skill, computer.ID).Scan(&number)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("fetch a skill for a run: %w", err)
	}
	return number, nil
}

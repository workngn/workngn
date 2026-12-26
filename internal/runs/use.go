package runs

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/workspaces"
)

// This file adds up what agents used in one month. Nothing is counted twice or stored for it: it all
// comes from the stretches of the runs. It names no ticket, project or channel, because the person who
// reads it may not be allowed to see them.

// Use is what agents used in one month, as far as one person may see it.
type Use struct {
	Month                         time.Time
	Months                        []time.Time // this month, and all others with something to see, the newest first
	Total                         UseLine
	People, Agents, Tools, Models []UseLine // the most expensive one is first. People is only for owners
}

// UseLine adds up some runs.
type UseLine struct {
	Name     string // of the person, the agent or the model, or the code of the coding tool. Empty if nobody knows the model
	Owner    string // only for an agent: whose it is
	Gone     bool   // the person left the workspace, or the agent is archived
	Runs     int64
	Unknown  int64         // how many of them have a cost that nobody knows, at least in part
	Worked   time.Duration // without the time that an agent waited for an answer
	Billions int64         // the known cost, in billionths of a dollar, as AI help counts it

	UnknownTokens int64  // how many of the runs have tokens that nobody knows, at least in part
	Tokens        Tokens // the known ones
}

func (l *UseLine) add(more UseLine) {
	l.Runs += more.Runs
	l.Unknown += more.Unknown
	l.Worked += more.Worked
	l.Billions += more.Billions
	l.UnknownTokens += more.UnknownTokens
	l.Tokens.Input += more.Tokens.Input
	l.Tokens.Cached += more.Tokens.Cached
	l.Tokens.Output += more.Tokens.Output
}

// used is every stretch that is over and that this person may see. An owner sees all, and a member those of
// the runs that they started. As for a computer's limit, a stretch belongs to the time when it began.
const used = `
	FROM run_stretches AS s JOIN runs AS r ON r.id = s.run_id
	WHERE r.workspace_id = $1 AND ($2 OR r.starter_id = $3) AND least(s.ended_at, r.ended_at) IS NOT NULL`

// Use returns one month in UTC. An empty one means now. Owners see everyone's runs, and members only their own.
func (s *Service) Use(ctx context.Context, workspace workspaces.Workspace, userID string, month time.Time) (use Use, err error) {
	now := time.Now().UTC()
	thisMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if month.IsZero() {
		month = thisMonth
	}
	use.Month = month
	all := workspace.Role == workspaces.Owner
	rows, _ := s.db.Query(ctx, "SELECT DISTINCT date_trunc('month', s.taken_at AT TIME ZONE 'UTC')::date"+used, workspace.ID, all, userID) // CollectRows reports the error
	if use.Months, err = pgx.CollectRows(rows, pgx.RowTo[time.Time]); err != nil {
		return Use{}, fmt.Errorf("list the months of runs: %w", err)
	}
	if !slices.ContainsFunc(use.Months, thisMonth.Equal) {
		use.Months = append(use.Months, thisMonth)
	}
	slices.SortFunc(use.Months, func(a, b time.Time) int { return b.Compare(a) })

	rows, _ = s.db.Query(ctx, `
		SELECT r.starter_id::text, r.agent_id::text, r.model, u.name, m.removed_at IS NOT NULL, a.name, o.name, a.archived_at IS NOT NULL, r.tool,
			month.unknown, month.seconds, month.cost, month.unknown_tokens, month.tokens_in, month.tokens_cached, month.tokens_out
		FROM (
			SELECT s.run_id, bool_or(NOT s.cost_known) AS unknown,
				sum(greatest(0, extract(epoch FROM least(s.ended_at, r.ended_at) - s.taken_at)))::double precision AS seconds,
				coalesce(sum(round(s.cost * 1e9)) FILTER (WHERE s.cost_known), 0)::bigint AS cost,
				bool_or(s.tokens_in IS NULL) AS unknown_tokens, coalesce(sum(s.tokens_in), 0)::bigint AS tokens_in,
				coalesce(sum(s.tokens_cached), 0)::bigint AS tokens_cached, coalesce(sum(s.tokens_out), 0)::bigint AS tokens_out`+used+`
				AND s.taken_at >= $4 AND s.taken_at < $5
			GROUP BY s.run_id
		) AS month
		JOIN runs AS r ON r.id = month.run_id
		JOIN members AS m ON m.workspace_id = r.workspace_id AND m.user_id = r.starter_id
		JOIN users AS u ON u.id = r.starter_id
		JOIN agents AS a ON a.id = r.agent_id
		JOIN users AS o ON o.id = a.owner_id`, workspace.ID, all, userID, month, month.AddDate(0, 1, 0)) // ForEachRow reports the error
	people, agents, tools, models := map[string]*UseLine{}, map[string]*UseLine{}, map[string]*UseLine{}, map[string]*UseLine{}
	var personID, agentID, model, person, agent, owner, tool string
	var left, archived, unknown, unknownTokens bool
	var seconds float64
	var cost int64
	var tokens Tokens
	_, err = pgx.ForEachRow(rows, []any{&personID, &agentID, &model, &person, &left, &agent, &owner, &archived, &tool, &unknown, &seconds, &cost,
		&unknownTokens, &tokens.Input, &tokens.Cached, &tokens.Output}, func() error {
		run := UseLine{Runs: 1, Worked: time.Duration(seconds * float64(time.Second)), Billions: cost, Tokens: tokens}
		if unknown {
			run.Unknown = 1
		}
		if unknownTokens {
			run.UnknownTokens = 1
		}
		use.Total.add(run)
		addTo(people, personID, UseLine{Name: person, Gone: left}, run)
		addTo(agents, agentID, UseLine{Name: agent, Owner: owner, Gone: archived}, run)
		addTo(tools, tool, UseLine{Name: tool}, run)
		addTo(models, model, UseLine{Name: model}, run)
		return nil
	})
	if err != nil {
		return Use{}, fmt.Errorf("add up runs: %w", err)
	}
	if all {
		use.People = sorted(people)
	}
	use.Agents, use.Tools, use.Models = sorted(agents), sorted(tools), sorted(models)
	return use, nil
}

// addTo adds a run to the line of one key, and starts the line if it's new.
func addTo(lines map[string]*UseLine, key string, start, run UseLine) {
	if lines[key] == nil {
		lines[key] = &start
	}
	lines[key].add(run)
}

func sorted(lines map[string]*UseLine) []UseLine {
	list := make([]UseLine, 0, len(lines))
	for _, line := range lines {
		list = append(list, *line)
	}
	slices.SortFunc(list, func(a, b UseLine) int {
		return cmp.Or(cmp.Compare(b.Billions, a.Billions), cmp.Compare(b.Worked, a.Worked), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Owner, b.Owner))
	})
	return list
}

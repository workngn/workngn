package runs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/visible"
)

// mostWorking is how many runs one computer works on at once, also if it says that it has more places.
const mostWorking = 2

// Question is the number of a question from a computer. Questions can arrive late and in another order.
// With the number, we know which one the computer wrote first.
type Question struct {
	// Start counts how often the runner was started. It writes the new number to its disk before it asks
	// anything. If an old copy of the disk comes back, the number is too low. Then we may not notice that
	// the computer forgot a run, and the run ends because of the silence.
	Start int64
	Count int64 // from 1, for Take and Hear together
}

func (q Question) valid() bool { return q.Start > 0 && q.Count > 0 }

// Taking is what a computer says when it asks for work. The claim is a random UUID that it has already
// written to its disk. It asks with the same one until it gets a run, also after hearing that there is
// none. So if an old question arrives late and takes a run, the next question finds it.
type Taking struct {
	Question Question
	Claim    string
	Projects []string // the approved ones
	Places   int      // how many more runs it can work on
	GoesOn   bool     // it can go on with a paused run, and with earlier work. Runners from before can't
	Tools    []string // the coding tools that it can start. Empty from a runner that knows only Claude Code
}

// ready is true for a paused run that can go on: a person has answered, and its computer isn't waiting to
// try again.
const ready = `(runs.state = 'paused' AND (runs.held_until IS NULL OR runs.held_until < clock_timestamp()) AND ` + answered + `)`

// Take gives the computer the next run that it can work on. One that got its answer comes before those that
// wait, the oldest first. It returns nil if there is none. With a claim that already has a run, it returns
// that one, which may have ended meanwhile.
func (s *Service) Take(ctx context.Context, computer computers.Known, taking Taking) (*Run, error) {
	if !taking.Question.valid() {
		return nil, ErrNoQuestion
	}
	claim, ok := uuid(taking.Claim)
	if !ok {
		return nil, ErrInvalidClaim
	}
	taking.Claim = claim.String()
	if len(taking.Tools) == 0 {
		taking.Tools = []string{"claude"} // it would start that for every run
	}
	taking.Projects = slices.DeleteFunc(slices.Clone(taking.Projects), func(id string) bool { _, ok := uuid(id); return !ok })
	tried := []string{}
	for {
		if run, err := s.claimed(ctx, s.db, computer, taking.Claim); err != nil || run != nil {
			return run, err
		}
		// We look without a lock, because locking a run comes last. take checks everything again.
		next, err := one(ctx, s.db, `
			WHERE id = (
				SELECT runs.id FROM runs JOIN agents AS a ON a.id = runs.agent_id
				WHERE runs.workspace_id = $1 AND a.computer_id = $2 AND a.archived_at IS NULL
					AND (runs.state = 'waiting' AND (runs.continues_id IS NULL OR $5) AND NOT `+commentsGone+` AND NOT `+textChanged+` AND NOT `+computerChanged+` AND NOT `+blocked+`
						OR $5 AND runs.computer_id = $2 AND `+ready+`)
					AND runs.project_id = ANY ($3::uuid[]) AND `+fmt.Sprintf(approved, "$2", "runs.project_id")+` AND NOT `+archived+` AND runs.id <> ALL ($4::uuid[]) AND runs.tool = ANY ($6)
					AND NOT EXISTS (SELECT 1 FROM runs AS w WHERE w.agent_id = runs.agent_id AND w.state = 'working')
				ORDER BY runs.state = 'waiting', runs.created_at, runs.id LIMIT 1)`, computer.WorkspaceID, computer.ID, taking.Projects, tried, taking.GoesOn, taking.Tools)
		if errors.Is(err, ErrNotFound) {
			// Our first try with this claim may have taken the last run a moment ago.
			return s.claimed(ctx, s.db, computer, taking.Claim)
		}
		if err != nil {
			return nil, fmt.Errorf("look for a run: %w", err)
		}
		taken, full, err := s.take(ctx, computer, taking, next)
		if err != nil {
			return nil, fmt.Errorf("take run: %w", err)
		}
		if taken != nil {
			_ = s.follow(ctx, *taken) // Check repeats it if this fails
		}
		if taken != nil || full {
			return taken, nil
		}
		tried = append(tried, next.ID)
	}
}

// claimed returns the run that a claim already has. If that was for an earlier stretch, the run comes with
// that number, and as one that must not start.
func (s *Service) claimed(ctx context.Context, db querier, computer computers.Known, claim string) (*Run, error) {
	var stretch int
	rows, _ := db.Query(ctx, "SELECT number FROM run_stretches WHERE claim = $1", claim) // CollectExactlyOneRow reports the error
	stretch, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look for a claim: %w", err)
	}
	run, err := one(ctx, db, "WHERE id = (SELECT run_id FROM run_stretches WHERE claim = $1)", claim)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("look for a claim: %w", err)
	case run.ComputerID != computer.ID:
		return nil, ErrNotFound // someone else's
	}
	if stretch != run.Stretch {
		run.Stretch, run.Stopping = stretch, true
	}
	return &run, nil
}

// take tries to give one run to the computer. It returns nil if something has changed meanwhile, and
// full if the computer has no place for any run.
func (s *Service) take(ctx context.Context, computer computers.Known, taking Taking, next Run) (taken *Run, full bool, err error) {
	var ownerID string
	if err := s.db.QueryRow(ctx, "SELECT owner_id::text FROM agents WHERE id = $1", next.AgentID).Scan(&ownerID); err != nil {
		return nil, false, err // an agent's owner never changes
	}
	err = s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		people := []string{next.StarterID, ownerID}
		slices.Sort(people)
		for _, personID := range slices.Compact(people) {
			if _, err := members.Lock(ctx, tx, computer.WorkspaceID, personID); errors.Is(err, members.ErrNotFound) {
				return nil // Check ends the run
			} else if err != nil {
				return err
			}
		}
		// All tries of one computer wait for each other here, so it never gets more than its places.
		var works bool
		if err := tx.QueryRow(ctx, "SELECT disconnected_at IS NULL FROM computers WHERE id = $1 FOR NO KEY UPDATE", computer.ID).Scan(&works); err != nil {
			return err
		}
		if !works {
			return computers.ErrDisconnected
		}
		if taken, err = s.claimed(ctx, tx, computer, taking.Claim); err != nil || taken != nil {
			return err
		}
		var working int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM runs WHERE computer_id = $1 AND state = 'working'", computer.ID).Scan(&working); err != nil {
			return err
		}
		if taking.Places < 1 || working >= mostWorking {
			full = true
			return nil
		}
		var free bool
		err := tx.QueryRow(ctx, "SELECT computer_id = $2 AND archived_at IS NULL FROM agents WHERE id = $1 FOR NO KEY UPDATE", next.AgentID, computer.ID).Scan(&free)
		if err != nil || !free {
			return err
		}
		err = tx.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 FROM runs WHERE agent_id = $1 AND state = 'working')", next.AgentID).Scan(&free)
		if err != nil || !free {
			return err
		}
		now, err := one(ctx, tx, "WHERE id = $1 FOR UPDATE", next.ID)
		if err != nil {
			return err
		}
		// A paused run already had its yes, and began when nothing blocked its ticket.
		fits := "state = 'waiting' AND NOT " + commentsGone + " AND NOT " + textChanged + " AND NOT " + computerChanged + " AND NOT " + blocked
		if now.State == Paused {
			fits = "computer_id = $2 AND " + ready
		}
		if err := tx.QueryRow(ctx, "SELECT "+fits+" AND NOT "+archived+" AND $2::uuid IS NOT NULL FROM runs WHERE id = $1", now.ID, computer.ID).Scan(&free); err != nil || !free {
			return err
		}
		// The computer is locked, and so nobody can take back an approval meanwhile.
		if err := tx.QueryRow(ctx, "SELECT "+fmt.Sprintf(approved, "$1", "$2"), computer.ID, now.ProjectID).Scan(&free); err != nil || !free {
			return err
		}
		if allowed, err := s.allowed(ctx, tx, now.WorkspaceID, now.TicketID, now.AgentID, now.StarterID); err != nil || !allowed {
			return err // without the right, Check ends the run
		}
		_, err = tx.Exec(ctx, `
			UPDATE runs SET state = 'working', computer_id = $2, claim = $3, asked_start = $4, asked_count = $5,
				taken_at = coalesce(taken_at, clock_timestamp()), heard_at = clock_timestamp(),
				stretch = CASE state WHEN 'paused' THEN stretch + 1 ELSE stretch END, hold_reason = '', held_until = NULL, cost_known = false
			WHERE id = $1`, now.ID, computer.ID, taking.Claim, taking.Question.Start, taking.Question.Count)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO run_stretches (workspace_id, run_id, number, claim, taken_at) SELECT workspace_id, id, stretch, claim, heard_at FROM runs WHERE id = $1", now.ID)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, now.WorkspaceID, now.ID); err != nil {
			return err
		}
		now, err = one(ctx, tx, "WHERE id = $1", now.ID)
		taken = &now
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return taken, full, nil
}

// Holds is everything that a computer knew about its runs when it wrote the question. It must be
// complete: a run belongs to it until End has got an answer, and a claim until it has got a run.
type Holds struct {
	Question Question
	Runs     []string
	Claims   []string
	// PausedUntil is when the computer takes new runs again, if its limit for today is reached.
	PausedUntil *time.Time
	Limits      *Limits // nil from an older runner
}

// Limits is the most that one run may take on a computer. Its owner chooses that there, and the computer
// keeps to it by itself. We only show it.
type Limits struct{ Minutes, Cost int }

// good leaves room for more than a computer can choose today.
func (l Limits) good() bool {
	return l.Minutes > 0 && l.Minutes <= 1440 && l.Cost > 0 && l.Cost <= 1000
}

var ErrBadLimits = errors.New("these aren't limits for a run")

// Hear is called when a computer connects and every 30 seconds, with everything that it holds. It
// returns the runs that must stop now, and whether something may be waiting. A run of this computer
// that it doesn't name counts as interrupted, but only if it took the run before it wrote this question.
func (s *Service) Hear(ctx context.Context, computer computers.Known, holds Holds) (stop []string, more bool, err error) {
	if !holds.Question.valid() {
		return nil, false, ErrNoQuestion
	}
	if holds.Limits != nil && !holds.Limits.good() {
		return nil, false, ErrBadLimits
	}
	if err := s.saveLimits(ctx, computer, holds); err != nil {
		return nil, false, err
	}
	held, claims := []string{}, []string{}
	for _, text := range holds.Runs {
		if id, ok := uuid(text); ok && !slices.Contains(held, id.String()) {
			held = append(held, id.String())
		}
	}
	for _, text := range holds.Claims {
		if id, ok := uuid(text); ok {
			claims = append(claims, id.String())
		}
	}
	// One statement for each run, sorted. Together they could wait for someone in a circle.
	slices.Sort(held)
	for _, id := range held {
		var goesOn bool
		err := s.db.QueryRow(ctx, `
			UPDATE runs SET heard_at = clock_timestamp() WHERE id = $1 AND computer_id = $2 AND state = 'working'
			RETURNING stop_asked_at IS NULL`, id, computer.ID).Scan(&goesOn)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, false, fmt.Errorf("hear about a run: %w", err)
		}
		if !goesOn {
			stop = append(stop, id)
		}
	}
	const forgotten = `computer_id = $1 AND state = 'working' AND id <> ALL ($2::uuid[]) AND claim <> ALL ($3::uuid[])
		AND (asked_start, asked_count) < ($4::bigint, $5::bigint)`
	rows, _ := s.db.Query(ctx, "SELECT id::text FROM runs WHERE "+forgotten, computer.ID, held, claims, holds.Question.Start, holds.Question.Count) // CollectRows reports the error
	lost, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, fmt.Errorf("look for forgotten runs: %w", err)
	}
	for _, id := range lost {
		if _, err := s.interrupt(ctx, computer.WorkspaceID, id, ComputerForgotIt, "true"); err != nil {
			return nil, false, err
		}
	}
	err = s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM runs AS r JOIN agents AS a ON a.id = r.agent_id
			WHERE r.state = 'waiting' AND r.workspace_id = $1 AND a.computer_id = $2 AND a.archived_at IS NULL)
			OR EXISTS (SELECT 1 FROM runs WHERE runs.workspace_id = $1 AND runs.computer_id = $2 AND `+ready+`)`,
		computer.WorkspaceID, computer.ID).Scan(&more)
	if err != nil {
		return nil, false, fmt.Errorf("look for waiting runs: %w", err)
	}
	return stop, more, nil
}

// saveLimits remembers what one run may take on the computer, and until when it takes no new one. It tells the
// pages if that has changed.
func (s *Service) saveLimits(ctx context.Context, computer computers.Known, holds Holds) error {
	const changed = "id = $1 AND (paused_until, run_minutes, run_cost) IS DISTINCT FROM ($2::timestamptz, $3::integer, $4::integer)"
	var minutes, cost *int
	if holds.Limits != nil {
		minutes, cost = &holds.Limits.Minutes, &holds.Limits.Cost
	}
	var is bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM computers WHERE "+changed+")", computer.ID, holds.PausedUntil, minutes, cost).Scan(&is); err != nil {
		return fmt.Errorf("look for new limits: %w", err)
	}
	if !is {
		return nil // as nearly always
	}
	err := s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE computers SET paused_until = $2, run_minutes = $3, run_cost = $4 WHERE "+changed, computer.ID, holds.PausedUntil, minutes, cost); err != nil {
			return err
		}
		_, err := events.Record(ctx, tx, computer.WorkspaceID, events.Event{Kind: events.ComputersChanged})
		return err
	})
	if err != nil {
		return fmt.Errorf("save limits: %w", err)
	}
	return nil
}

// Hint returns a text that is different whenever this computer should ask again: another run waits for
// its agents, a waiting one isn't blocked any more or got its folder, a paused one can go on, one of its runs
// must stop, or someone sent a message to a working agent. It is empty if there is nothing to do.
func (s *Service) Hint(ctx context.Context, computer computers.Known) (hint string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(string_agg(runs.id::text || ' ' || runs.state || runs.stretch || CASE WHEN `+blocked+` THEN ' blocked' ELSE '' END
			|| CASE WHEN `+fmt.Sprintf(approved, "$2", "runs.project_id")+` THEN '' ELSE ' without a folder' END
			|| CASE WHEN runs.stop_asked_at IS NULL THEN '' ELSE ' stop' END
			|| coalesce((SELECT ' message ' || max(p.number) FROM run_parts AS p WHERE p.run_id = runs.id AND `+unheard+`), ''), ',' ORDER BY runs.id), '')
		FROM runs JOIN agents AS a ON a.id = runs.agent_id
		WHERE runs.workspace_id = $1 AND (runs.state = 'waiting' AND a.computer_id = $2 AND a.archived_at IS NULL
			OR runs.state = 'working' AND runs.computer_id = $2 AND (runs.stop_asked_at IS NOT NULL
				OR EXISTS (SELECT 1 FROM run_parts AS p WHERE p.run_id = runs.id AND `+unheard+`))
			OR runs.computer_id = $2 AND `+ready+`)`, computer.WorkspaceID, computer.ID).Scan(&hint)
	if err != nil {
		return "", fmt.Errorf("look for work: %w", err)
	}
	return hint, nil
}

// TicketName returns the name of the run's ticket, such as APP-12.
func (s *Service) TicketName(ctx context.Context, run Run) (name string, err error) {
	err = s.db.QueryRow(ctx, "SELECT p.prefix || '-' || t.number FROM tickets AS t JOIN projects AS p ON p.id = t.project_id WHERE t.workspace_id = $1 AND t.id = $2",
		run.WorkspaceID, run.TicketID).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("find the run's ticket: %w", err)
	}
	return name, nil
}

// interrupt ends a working run whose computer is gone, if the condition still holds. If the server had asked
// for the stop, its reason stays: a disconnected computer never answers, and people should read why.
func (s *Service) interrupt(ctx context.Context, workspaceID, id, reason, condition string, args ...any) (changed bool, err error) {
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `
			UPDATE runs SET state = 'interrupted', reason = CASE WHEN stop_asked_at IS NOT NULL AND stop_asked_by IS NULL THEN reason ELSE $2 END, ended_at = clock_timestamp()
			WHERE id = $1 AND state = 'working' AND `+condition, append([]any{id, reason}, args...)...)
		if err != nil || result.RowsAffected() == 0 {
			return err
		}
		changed = true
		if _, err := tx.Exec(ctx, "UPDATE run_stretches SET ended_at = clock_timestamp() WHERE run_id = $1 AND ended_at IS NULL", id); err != nil {
			return err
		}
		return record(ctx, tx, workspaceID, id)
	})
	if err != nil {
		return false, fmt.Errorf("interrupt run: %w", err)
	}
	return changed, nil
}

// Confirm is the last question before the agent starts. Without a yes, the computer must not start it.
func (s *Service) Confirm(ctx context.Context, computer computers.Known, runID string) error {
	id, ok := uuid(runID)
	if !ok {
		return ErrNotFound
	}
	var goesOn bool
	err := s.db.QueryRow(ctx, `
		UPDATE runs SET heard_at = CASE state WHEN 'working' THEN clock_timestamp() ELSE heard_at END
		WHERE id = $1 AND computer_id = $2 RETURNING state = 'working' AND stop_asked_at IS NULL`, id, computer.ID).Scan(&goesOn)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return fmt.Errorf("confirm run: %w", err)
	case !goesOn:
		return ErrOver
	}
	return nil
}

// Result is how a run ended, or a stretch of it, as its computer tells it.
type Result struct {
	Stretch                        int // 0 means the first, for runners from before
	State                          State
	Reason, Detail                 string
	Branch, Commit, Version, Model string
	Work                           *Work
	Summary                        *Summary // nil if the agent never worked
	Cost                           float64  // in US$
	CostKnown                      bool
	Tokens                         *Tokens // nil if nobody knows them
}

// Tokens is how much a model read and wrote. Cached is the part of the input that the AI service still had.
type Tokens struct{ Input, Cached, Output int64 }

const mostTokens = 10_000_000_000 // more than any run can use

// Work is what a run left behind on its computer. The agent chose the names.
type Work struct {
	Folder  string   // the name of the copy's folder
	Saved   bool     // it's on the branch, and not only in the folder
	Files   int      // changed ones
	Hidden  int      // new ones that ignore rules from the agent hide
	LeftOut []string // not on the branch
	Secret  []string // not on the branch either, because they hold a key of the computer's owner or a secret of the agent
	Hooks   []string // changed files that a person's Git would start in the folder
	Unclear []string // Git settings that we can't follow
	// SecretsLost means that the work never gets onto a branch, because the computer doesn't know the agent's
	// secrets any more. So it can't look for them in the files.
	SecretsLost bool `json:",omitempty"`
}

// Summary is what people read first about a run that ended.
type Summary struct {
	Said         string // the agent's last message. It's the agent's word, and nobody checked it
	Cut          bool   // it was longer
	Ran          int    // commands that ran to their end, as the computer saw it
	Commands     []Command
	ChangedAfter bool // the agent changed files after its last command
}

// Command is one of the last commands of a run, and how it ended the last time.
type Command struct {
	Text   string
	Failed bool
}

// after adds what the run did before the agent's last question, because the computer only counts since then.
// Otherwise people could read that nothing was tested, although tests failed before. changed says whether files
// changed since. The agent's words stay the newest ones.
func (s Summary) after(before *Summary, changed bool) Summary {
	if before == nil {
		return s
	}
	if s.Ran == 0 {
		s.ChangedAfter = before.ChangedAfter || changed && before.Ran > 0
	}
	s.Ran = min(s.Ran+before.Ran, 1e6)
	earlier := slices.DeleteFunc(slices.Clone(before.Commands), func(old Command) bool {
		return slices.ContainsFunc(s.Commands, func(one Command) bool { return one.Text == old.Text })
	})
	s.Commands = append(earlier, s.Commands...)
	s.Commands = s.Commands[max(0, len(s.Commands)-mostCommands):]
	return s
}

const mostCommands = 5 // of the last ones, in a summary

// clean makes the texts safe to show. What is too much is cut, because a summary must never keep a run
// from ending.
func (s *Summary) clean() error {
	if s.Ran < 0 || s.Ran > 1e6 {
		return ErrInvalidResult
	}
	most := func(text string, count int) string {
		if runes := []rune(text); len(runes) > count {
			return string(runes[:count])
		}
		return text
	}
	said := most(plain(strings.ToValidUTF8(s.Said, "")), 8000)
	s.Cut, s.Said = s.Cut || utf8.RuneCountInString(s.Said) > 8000, said
	s.Commands = slices.Clone(s.Commands[max(0, len(s.Commands)-mostCommands):])
	for i := range s.Commands {
		s.Commands[i].Text = most(visible.Text(strings.ToValidUTF8(s.Commands[i].Text, "")), 400)
	}
	return nil
}

// clean makes the names safe to show.
func (w *Work) clean() error {
	if w.Files < 0 || w.Files > 1e9 || w.Hidden < 0 || w.Hidden > 1e9 {
		return ErrInvalidResult
	}
	name := func(text *string) bool {
		*text = visible.Text(*text)
		return utf8.ValidString(*text) && utf8.RuneCountInString(*text) <= 500
	}
	if !name(&w.Folder) {
		return ErrInvalidResult
	}
	for _, list := range [][]string{w.LeftOut, w.Secret, w.Hooks, w.Unclear} {
		if len(list) > 30 {
			return ErrInvalidResult
		}
		for i := range list {
			if !name(&list[i]) {
				return ErrInvalidResult
			}
		}
	}
	return nil
}

// clean refuses what no runner of ours would send. The texts come from a computer that we don't control.
// Those for people lose what nobody could see, or what would turn the reading direction around. The
// others mean something to programs, so we don't change them.
func (r Result) clean() (Result, error) {
	if !slices.Contains([]State{Finished, Failed, Stopped, Interrupted}, r.State) || math.IsNaN(r.Cost) || r.Cost < 0 || r.Cost > 1e6 {
		return Result{}, ErrInvalidResult
	}
	if t := r.Tokens; t != nil && (min(t.Input, t.Cached, t.Output) < 0 || t.Cached > t.Input || max(t.Input, t.Output) > mostTokens) {
		return Result{}, ErrInvalidResult
	}
	for _, text := range []*string{&r.Detail, &r.Version, &r.Model} {
		if !utf8.ValidString(*text) {
			return Result{}, ErrInvalidResult
		}
		*text = visible.Text(*text)
	}
	for _, text := range []struct {
		value *string
		most  int
	}{{&r.Reason, 40}, {&r.Detail, 500}, {&r.Branch, 200}, {&r.Commit, 64}, {&r.Version, 40}, {&r.Model, 100}} {
		if !utf8.ValidString(*text.value) || utf8.RuneCountInString(*text.value) > text.most || visible.Text(*text.value) != *text.value {
			return Result{}, ErrInvalidResult
		}
	}
	if r.Work != nil {
		if err := r.Work.clean(); err != nil {
			return Result{}, err
		}
	}
	if r.Summary != nil {
		summary := *r.Summary
		if err := summary.clean(); err != nil {
			return Result{}, err
		}
		r.Summary = &summary
	}
	return r, nil
}

// Check looks after all open runs, every few seconds. It ends those whose computer is gone, whose agent
// was archived, whose project was archived, whose folder isn't approved any more, or whose people lost their
// rights, and paused ones that nobody answers. So no other package has to tell us about that. It also moves the tickets that haven't followed
// their run yet.
func (s *Service) Check(ctx context.Context) error {
	s.wake(time.Now())
	rows, _ := s.db.Query(ctx, selectRuns+"WHERE state IN ('waiting', 'working', 'paused') ORDER BY id") // CollectRows reports the error
	open, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Run])
	if err != nil {
		return fmt.Errorf("check runs: %w", err)
	}
	problems := []error{s.settle(ctx)} // one broken run must not protect the others
	for _, run := range open {
		if err := errors.Join(s.check(ctx, run), s.endLate(ctx, run)); err != nil {
			problems = append(problems, fmt.Errorf("check run %s: %w", run.ID, err))
		}
	}
	return errors.Join(append(problems, s.followAll(ctx))...)
}

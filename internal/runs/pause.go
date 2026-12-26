package runs

import (
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"workbench/internal/computers"
	"workbench/internal/visible"
)

// A run has one or more stretches. Each is one start of the coding tool, with its own claim and its own
// cost. A new one begins only after the computer has told us how the one before ended, so two never work at
// once. In between, the run is paused. The limits count for all stretches together.

const (
	mostQuestions = 10 // in one run. After that, a question is simply the end
	mostAsked     = 2000
	mostChoices   = 4
	mostChoice    = 200
	mostAnswer    = 10_000
	patience      = 24 * time.Hour  // for an answer
	holdTime      = 5 * time.Minute // until a computer that couldn't go on tries again
)

var (
	ErrAnswered       = errors.New("this question has an answer already, or there is a newer one")
	ErrMessageChanged = errors.New("the message has other words now, or is gone")
	ErrInvalidAnswer  = errors.New("an answer needs between 1 and 10,000 characters")
)

// AnsweredError is an ErrAnswered that names who was first, if someone was.
type AnsweredError struct{ By string }

func (e *AnsweredError) Error() string { return ErrAnswered.Error() }
func (e *AnsweredError) Unwrap() error { return ErrAnswered }

// The kinds of what an agent asks.
const (
	KindQuestion = "question"
	KindCommand  = "command"
	KindAction   = "action" // one call of a connected tool
)

// Asked is what an agent asked. All texts are plain and from the agent. An answer to a question never allows
// it anything. For a command and an action, see Decide.
type Asked struct {
	Number  int // from 1
	Kind    string
	Text    string // the question, or the command
	Choices []string
	At      time.Time
	Answer  *Part // nil until someone answers or decides. Without a name, nobody decided in time
	// Only for a command and an action:
	Reason   string
	Until    *time.Time
	Decision Decision // empty while it's open
	Call     *Called  // only for an action. From a computer, only its number counts
}

// clean cuts what is too long. It never refuses, because then the run would stay open.
func (a Asked) clean() Asked {
	cut := func(text string, most int) string {
		runes := []rune(strings.TrimSpace(strings.ToValidUTF8(text, "")))
		return string(runes[:min(len(runes), most)])
	}
	if a.Kind == KindCommand {
		return a.cleanCommand()
	}
	if a.Kind == KindAction {
		return Asked{Kind: KindAction, Choices: []string{}, Reason: cut(plain(a.Reason), mostAsked), Call: a.Call}
	}
	clean := Asked{Kind: KindQuestion, Text: cut(plain(a.Text), mostAsked), Choices: []string{}}
	for _, choice := range a.Choices {
		if choice = cut(visible.Text(strings.ToValidUTF8(choice, "")), mostChoice); choice != "" && len(clean.Choices) < mostChoices {
			clean.Choices = append(clean.Choices, choice)
		}
	}
	return clean
}

// answered is true if a paused run needs nobody any more: its newest question has an answer or a decision,
// or it goes on by itself.
const answered = `(runs.goes_on OR ` + decided + ` OR EXISTS (SELECT 1 FROM run_parts AS p WHERE p.run_id = runs.id AND p.kind = 'answer'
	AND p.question = (SELECT max(q.number) FROM run_questions AS q WHERE q.run_id = runs.id)))`

// unanswered is true if a paused run has waited too long for a person.
func unanswered(ctx context.Context, tx pgx.Tx, runID string) (late bool, err error) {
	err = tx.QueryRow(ctx, `
		SELECT runs.state = 'paused' AND NOT `+answered+` AND NOT EXISTS (SELECT 1 FROM run_questions AS q
			WHERE q.run_id = runs.id AND q.asked_at > clock_timestamp() - make_interval(secs => $2))
		FROM runs WHERE id = $1`, runID, patience.Seconds()).Scan(&late)
	return late, err
}

// End saves how a run ended. If it already counts as interrupted, that stays, and only the branch, the
// cost and the like are added. The first result counts, so sending it twice changes nothing.
func (s *Service) End(ctx context.Context, computer computers.Known, runID string, result Result) (Run, error) {
	run, err := s.report(ctx, computer, runID, result, nil)
	if err != nil {
		return Run{}, fmt.Errorf("end run: %w", err)
	}
	return run, nil
}

// Pause saves that the agent asked something, and that nothing of the run works any more. If a person
// asked for a stop meanwhile, the run is stopped instead.
func (s *Service) Pause(ctx context.Context, computer computers.Known, runID string, result Result, asked Asked) (Run, error) {
	clean := asked.clean()
	run, err := s.report(ctx, computer, runID, result, func(ctx context.Context, tx pgx.Tx, run Run) (State, string, error) {
		var call *int
		if clean.Kind == KindAction && clean.Call != nil {
			// People see what we stored, and not what the computer says now.
			err := tx.QueryRow(ctx, `SELECT number, tool || ': ' || action FROM run_calls AS c WHERE run_id = $1 AND number = $2 AND state = 'asked'
				AND NOT EXISTS (SELECT 1 FROM run_questions AS q WHERE q.run_id = c.run_id AND q.call = c.number)`, run.ID, clean.Call.Number).Scan(&call, &clean.Text)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return "", "", err
			}
		}
		if clean.Text == "" {
			return result.State, "", nil
		}
		var before int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM run_questions WHERE run_id = $1", run.ID).Scan(&before); err != nil {
			return "", "", err
		}
		if before >= mostQuestions {
			return result.State, "", nil
		}
		// Also if the run is over already: then people can still read what the agent wanted to know.
		_, err := tx.Exec(ctx, `
			INSERT INTO run_questions (workspace_id, run_id, number, kind, text, choices, reason, call, asked_at, until)
			SELECT $1, $2, $3, $4, $5, $6, $7, $9, now.at, CASE WHEN $4 <> 'question' THEN now.at + make_interval(secs => $8) END
			FROM (SELECT clock_timestamp() AS at) AS now`, run.WorkspaceID, run.ID, before+1, clean.Kind, clean.Text, clean.Choices, clean.Reason, decideWithin.Seconds(), call)
		if err != nil {
			return "", "", err
		}
		if over, state, reason, err := spent(ctx, tx, run, result); err != nil || over {
			return state, reason, err // nothing is left for an answer
		}
		_, err = tx.Exec(ctx, "UPDATE runs SET goes_on = false WHERE id = $1", run.ID)
		return Paused, "", err
	})
	if err != nil {
		return Run{}, fmt.Errorf("pause run: %w", err)
	}
	return run, nil
}

// Hold saves that a computer took a run after the answer, but couldn't go on, for example because a person
// has unsaved work in the copy. The agent didn't start. The run stays paused, and the computer tries again
// a little later.
func (s *Service) Hold(ctx context.Context, computer computers.Known, runID string, stretch int, reason string) (Run, error) {
	run, err := s.report(ctx, computer, runID, Result{Stretch: stretch, State: Failed, Reason: reason, CostKnown: true, Tokens: &Tokens{}}, func(ctx context.Context, tx pgx.Tx, run Run) (State, string, error) {
		if stretch < 2 {
			return Failed, "", nil // it never asked anything
		}
		// However often the computer tries, it takes nothing of the agent's time.
		if _, err := tx.Exec(ctx, "UPDATE run_stretches SET ended_at = taken_at WHERE run_id = $1 AND number = $2", run.ID, stretch); err != nil {
			return "", "", err
		}
		_, err := tx.Exec(ctx, "UPDATE runs SET hold_reason = $2, held_until = clock_timestamp() + make_interval(secs => $3) WHERE id = $1 AND state = 'working'",
			run.ID, reason, holdTime.Seconds())
		return Paused, "", err
	})
	if err != nil {
		return Run{}, fmt.Errorf("hold run: %w", err)
	}
	return run, nil
}

// report saves how a stretch ended. pausing says whether the run can go on later. If not, it can give a reason that
// counts more than the computer's. Without pausing, the run is over.
func (s *Service) report(ctx context.Context, computer computers.Known, runID string, result Result, pausing func(ctx context.Context, tx pgx.Tx, run Run) (State, string, error)) (now Run, err error) {
	if result.Stretch == 0 {
		result.Stretch = 1
	}
	if result, err = result.clean(); err != nil {
		return Run{}, err
	}
	id, ok := uuid(runID)
	if !ok {
		return Run{}, ErrNotFound
	}
	err = s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		if now, err = one(ctx, tx, "WHERE id = $1 AND computer_id = $2 FOR UPDATE", id, computer.ID); err != nil {
			return err
		}
		var in, cached, out *int64
		if used := result.Tokens; used != nil {
			in, cached, out = &used.Input, &used.Cached, &used.Output
		}
		known, err := tx.Exec(ctx, `
			UPDATE run_stretches SET reported = true, cost = $3, cost_known = $4, ended_at = coalesce(ended_at, statement_timestamp()),
				tokens_in = $5, tokens_cached = $6, tokens_out = $7
			WHERE run_id = $1 AND number = $2 AND NOT reported`, id, result.Stretch, result.Cost, result.CostKnown, in, cached, out)
		if err != nil || known.RowsAffected() == 0 || result.Stretch != now.Stretch {
			return err // we know it already
		}
		state := result.State
		if pausing != nil {
			var reason string
			if state, reason, err = pausing(ctx, tx, now); err != nil {
				return err
			}
			result.Reason = cmp.Or(reason, result.Reason)
			if state == Paused && now.Stopping {
				state = Stopped
			}
		}
		if state == Paused && now.State == Working {
			result.Reason, result.Detail = "", ""
		}
		if result.Summary != nil {
			all := result.Summary.after(now.Summary, result.Commit != "" && result.Commit != now.Commit)
			result.Summary = &all
		}
		// If a person or the server asked for the stop, their reason stays. An agent that never started, or
		// changed nothing, takes nothing away from what the run did before.
		_, err = tx.Exec(ctx, `
			UPDATE runs SET
				state = CASE state WHEN 'working' THEN $3 ELSE state END,
				ended_at = CASE WHEN state = 'working' AND $3 <> 'paused' THEN statement_timestamp() ELSE ended_at END,
				reported_at = CASE WHEN state = 'working' AND $3 = 'paused' THEN NULL WHEN state = 'working' THEN statement_timestamp()
					ELSE greatest(statement_timestamp(), ended_at + interval '1 microsecond') END, -- always after the end, see Late in Run
				reason = CASE WHEN state <> 'working' OR $3 = 'stopped' AND stop_asked_at IS NOT NULL THEN reason ELSE $4 END,
				detail = $5, branch = coalesce(NULLIF($6, ''), branch), commit_id = coalesce(NULLIF($7, ''), commit_id),
				version = coalesce(NULLIF($8, ''), version), model = coalesce(NULLIF($9, ''), model),
				changes = CASE WHEN $10::jsonb IS NULL OR changes = 'deleted' THEN changes ELSE '' END, -- newer ones are coming
				work = coalesce($10, work), summary = coalesce($11, summary),
				cost = (SELECT sum(cost) FROM run_stretches WHERE run_id = $1), cost_known = (SELECT bool_and(cost_known) FROM run_stretches WHERE run_id = $1)
			WHERE id = $1 AND computer_id = $2`,
			id, computer.ID, state, result.Reason, result.Detail, result.Branch, result.Commit, result.Version, result.Model, result.Work, result.Summary)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, computer.WorkspaceID, id.String()); err != nil {
			return err
		}
		now, err = one(ctx, tx, "WHERE id = $1", id)
		return err
	})
	if err != nil {
		return Run{}, err
	}
	_ = s.follow(ctx, now) // Check repeats it if this fails
	return now, nil
}

// Reply is what a person sends as the answer to an agent's question.
type Reply struct {
	Question  int    // the number of the one that they saw
	Text      string // the words that they saw, with the IDs of mentioned people
	MessageID string // of the reply in the ticket's thread that they chose, or empty for their own words
}

// Answer saves a person's answer, and the run can go on. The first one wins. It never allows the agent
// anything: it's only text. Whoever may stop a run may also answer it.
func (s *Service) Answer(ctx context.Context, workspaceID, personID, runID string, reply Reply) error {
	if strings.TrimSpace(reply.Text) == "" || !utf8.ValidString(reply.Text) || strings.ContainsRune(reply.Text, 0) || utf8.RuneCountInString(reply.Text) > mostAnswer {
		return ErrInvalidAnswer
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		run, err := s.lockFor(ctx, tx, workspaceID, personID, runID)
		if err != nil {
			return err
		}
		var newest int
		var has, closed, decides bool
		err = tx.QueryRow(ctx, `
			SELECT coalesce((SELECT max(number) FROM run_questions WHERE run_id = $1), 0), `+answered+`, `+archived+`,
				EXISTS (SELECT 1 FROM run_questions WHERE run_id = $1 AND number = $2 AND kind <> 'question')
			FROM runs WHERE id = $1`, run.ID, reply.Question).Scan(&newest, &has, &closed, &decides)
		switch {
		case err != nil:
			return err
		case decides:
			return ErrNeedsDecision
		case has && reply.Question == newest:
			return s.same(ctx, tx, run, personID, reply)
		case newest > 0 && reply.Question != newest:
			return ErrAnswered
		case run.State != Paused || closed || newest == 0:
			return ErrOver
		}
		part, err := partOf(ctx, tx, run, personID, reply)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO run_parts (workspace_id, run_id, number, kind, message_id, author, sent_at, text, original, question, chosen_by, answered_by)
			SELECT $1, $2, coalesce(max(number), 0) + 1, 'answer', NULLIF($3, '')::uuid, $4, clock_timestamp(), $5, $6, $7, $8, $9 FROM run_parts WHERE run_id = $2`,
			workspaceID, run.ID, part.MessageID, part.Author, part.Text, part.Original, reply.Question, part.ChosenBy, personID)
		if err != nil {
			return err
		}
		if err := record(ctx, tx, workspaceID, run.ID); err != nil {
			return err
		}
		if personID == run.StarterID {
			return endAsks(ctx, tx, run)
		}
		return resolveAsk(ctx, tx, run, cmp.Or(part.ChosenBy, part.Author))
	})
	if err != nil {
		return fmt.Errorf("answer an agent: %w", err)
	}
	return nil
}

// same says nothing if this is the answer that is there already, from the same person, for example because
// the first reply got lost on its way to the page. Names don't count: two people can have the same one, and one
// person can change theirs. An answer from before migration 00077 doesn't say whose it is. Then everybody reads
// the name that was saved with it, also the person themself, because that is true in any case.
func (s *Service) same(ctx context.Context, tx pgx.Tx, run Run, personID string, reply Reply) error {
	sum := md5.Sum([]byte(reply.Text))
	var by string
	var again bool
	err := tx.QueryRow(ctx, `
		SELECT coalesce(NULLIF(p.chosen_by, ''), p.author), p.original = $3 AND coalesce(p.message_id::text, '') = lower($4)
			AND p.answered_by IS NOT DISTINCT FROM $5::uuid
		FROM run_parts AS p WHERE p.run_id = $1 AND p.kind = 'answer' AND p.question = $2`,
		run.ID, reply.Question, hex.EncodeToString(sum[:]), reply.MessageID, personID).Scan(&by, &again)
	if err != nil || again {
		return err
	}
	return &AnsweredError{by}
}

// partOf turns an answer into a part of the text for the agent. A chosen reply must be in the ticket's
// thread, and still have the words that the person saw.
func partOf(ctx context.Context, tx pgx.Tx, run Run, personID string, reply Reply) (Part, error) {
	sum := md5.Sum([]byte(reply.Text))
	part := Part{Kind: "answer", Text: reply.Text, Original: hex.EncodeToString(sum[:])}
	var name string
	if err := tx.QueryRow(ctx, "SELECT name FROM users WHERE id = $1", personID).Scan(&name); err != nil {
		return Part{}, err
	}
	part.Author = name
	if reply.MessageID != "" {
		message, ok := uuid(reply.MessageID)
		if !ok {
			return Part{}, ErrMessageChanged
		}
		var text, authorID string
		err := tx.QueryRow(ctx, `
			SELECT m.text, coalesce(a.name, u.name), coalesce(a.id, u.id)::text FROM messages AS m JOIN users AS u ON u.id = m.author_id
			LEFT JOIN agents AS a ON a.id = m.agent_id
			JOIN tickets AS t ON t.workspace_id = m.workspace_id AND t.thread_id IN (m.id, m.thread_id)
			WHERE t.workspace_id = $1 AND t.id = $2 AND m.id = $3 AND m.deleted_at IS NULL AND NOT m.notice`,
			run.WorkspaceID, run.TicketID, message).Scan(&text, &part.Author, &authorID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && text != reply.Text {
			return Part{}, ErrMessageChanged
		}
		if err != nil {
			return Part{}, err
		}
		part.MessageID = message.String()
		if authorID != personID {
			part.ChosenBy = name
		}
	}
	parts := []Part{part}
	err := nameMentions(ctx, tx, run.WorkspaceID, parts)
	return parts[0], err
}

// addQuestions gives each run its newest question, and the messages that people sent to its agent.
func addQuestions(ctx context.Context, tx pgx.Tx, list []Shown) error {
	for i := range list {
		if list[i].TakenAt == nil {
			continue
		}
		asked, err := newest(ctx, tx, list[i].ID)
		if err != nil {
			return err
		}
		list[i].Asked = asked
		if list[i].Sent, err = readSent(ctx, tx, "runs.id = $1", list[i].ID); err != nil {
			return err
		}
	}
	return nil
}

// newest returns the last question of a run with its answer, or nil.
func newest(ctx context.Context, db querier, runID string) (*Asked, error) {
	rows, _ := db.Query(ctx, `
		SELECT q.number, q.kind, q.text, q.choices, q.asked_at, q.reason, q.until, coalesce(q.decision, CASE WHEN q.until <= clock_timestamp() THEN 'refused' ELSE '' END),
			q.decided_by, coalesce(q.decided_at, q.until), c.number, coalesce(c.tool, ''), coalesce(c.action, ''), coalesce(c.fields, ''), coalesce(c.program, false)
		FROM run_questions AS q LEFT JOIN run_calls AS c ON c.run_id = q.run_id AND c.number = q.call
		WHERE q.run_id = $1 ORDER BY q.number DESC LIMIT 1`, runID) // CollectExactlyOneRow reports the error
	asked, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (a Asked, err error) {
		by := Part{Kind: "decision"}
		var call Called
		var number *int
		err = row.Scan(&a.Number, &a.Kind, &a.Text, &a.Choices, &a.At, &a.Reason, &a.Until, &a.Decision, &by.Author, &by.SentAt, &number, &call.Tool, &call.Action, &call.Fields, &call.Program)
		if number != nil {
			call.Number = *number
			a.Call = &call
		}
		if a.Decision != "" {
			a.Answer = &by
		}
		return a, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read an agent's question: %w", err)
	}
	if asked.Kind != KindQuestion {
		return &asked, nil
	}
	text, err := readText(ctx, db, runID)
	if err != nil {
		return nil, err
	}
	for _, part := range text.Parts {
		if part.Question == asked.Number {
			asked.Answer = &part
		}
	}
	return &asked, nil
}

// Next is what a computer needs for a stretch, besides the run itself.
type Next struct {
	Minutes int     // that are left of the run's limit, at least 1. For a runner that doesn't know Seconds
	Seconds int     // that are left of it
	Used    int     // seconds of all stretches before this one
	Cost    float64 // in US$, that is left
	Lines   int     // the last number in the log
	MayAsk  bool
	Asked   *Asked // with the answer, unless this is the first stretch
	// GoesOn means that there is earlier work: of this run, or of the one that it follows.
	GoesOn bool
	Folder string // of the copy with that work
	Said   string // what the agent said at its end
}

// Next returns it for a run that a computer has just taken.
func (s *Service) Next(ctx context.Context, run Run) (next Next, err error) {
	var questions int
	err = s.db.QueryRow(ctx, `
		SELECT (SELECT coalesce(max(number), 0) FROM run_log WHERE run_id = runs.id), (SELECT count(*) FROM run_questions WHERE run_id = runs.id)
		FROM runs WHERE id = $1`, run.ID).Scan(&next.Lines, &questions)
	if err != nil {
		return Next{}, fmt.Errorf("read what is left of a run: %w", err)
	}
	var cost float64
	if next.Used, cost, err = usedBefore(ctx, s.db, run.ID, run.Stretch); err != nil {
		return Next{}, fmt.Errorf("read what is left of a run: %w", err)
	}
	next.Seconds, next.Cost = max(0, run.MostMinutes*60-next.Used), max(0, run.MostCost-cost)
	next.Minutes = max(1, next.Seconds/60)
	next.MayAsk = questions < mostQuestions
	next.GoesOn = run.Stretch > 1 || run.ContinuesID != ""
	earlier := run
	if run.Work == nil && run.ContinuesID != "" {
		if earlier, err = one(ctx, s.db, "WHERE id = $1", run.ContinuesID); err != nil {
			return Next{}, fmt.Errorf("read the earlier run: %w", err)
		}
	}
	if earlier.Work != nil {
		next.Folder = earlier.Work.Folder
	}
	if earlier.Summary != nil {
		next.Said = earlier.Summary.Said
	}
	if run.Stretch > 1 {
		next.Asked, err = newest(ctx, s.db, run.ID)
	}
	return next, err
}

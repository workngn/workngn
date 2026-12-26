package runs

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"math"
	mathrand "math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/projects"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// world has a workspace with Ana, who owns it, and Bo. Bo has a laptop with an agent, Claude, that Ana
// may use too.
type world struct {
	t                          *testing.T
	pool                       *pgxpool.Pool
	log                        *events.Log
	runs                       *Service
	agents                     *agents.Service
	computers                  *computers.Service
	workspaces                 *workspaces.Service
	tickets                    *tickets.Service
	acme, ana, bo, app, claude string
	laptop                     computers.Known

	asked  atomic.Int64
	mu     sync.Mutex
	nobody map[string]bool // people and things that were forbidden, such as "ana use"
}

func (w *world) forbid(what string, yes bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.nobody[what] = yes
}

func (w *world) may(ctx context.Context, tx pgx.Tx, personID, what string) (yes bool, err error) {
	w.mu.Lock()
	no := w.nobody[personID+what]
	w.mu.Unlock()
	if no {
		return false, nil
	}
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM members WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL)", w.acme, personID).Scan(&yes)
	return yes, err
}

func (w *world) MayUse(ctx context.Context, tx pgx.Tx, _, personID, _ string) (bool, error) {
	return w.may(ctx, tx, personID, " use")
}

func (w *world) MaySee(ctx context.Context, tx pgx.Tx, _, personID, _ string) (bool, error) {
	return w.may(ctx, tx, personID, " see")
}

func newWorld(t *testing.T) *world {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log, people := events.New(pool), accounts.New(pool, true)
	w := &world{t: t, pool: pool, log: log, computers: computers.New(pool, log, people), workspaces: workspaces.New(pool, log),
		tickets: tickets.New(pool, log, nil), nobody: map[string]bool{}}
	w.agents, w.runs = agents.New(pool, log, w.computers), New(pool, log, w)
	w.runs.started = time.Now().Add(-time.Hour)
	for name, id := range map[string]*string{"Ana": &w.ana, "Bo": &w.bo} {
		account, _, err := people.SignUp(t.Context(), name, strings.ToLower(name)+"@example.com", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		*id = account.ID
	}
	acme, err := w.workspaces.Create(t.Context(), w.ana, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	w.acme = acme.ID
	w.exec("INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, w.bo)
	w.app = w.project("APP")
	w.laptop = w.computer(w.bo)
	w.claude = w.agent("Claude", w.laptop)
	return w
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) text(sql string, args ...any) (text string) {
	w.t.Helper()
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&text); err != nil {
		w.t.Fatal(err)
	}
	return text
}

func (w *world) project(prefix string) string {
	w.t.Helper()
	home := w.text("SELECT id::text FROM channels WHERE workspace_id = $1 ORDER BY created_at LIMIT 1", w.acme)
	made, err := projects.New(w.pool, w.log).Create(w.t.Context(), w.acme, w.ana, newID(), prefix, prefix, home)
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

func (w *world) computer(ownerID string) computers.Known {
	w.t.Helper()
	return computers.Known{WorkspaceID: w.acme, ID: w.text(`
		INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
		VALUES ($1, $2, 'Laptop', 'macOS', '1', uuid_send(gen_random_uuid())) RETURNING id::text`, w.acme, ownerID)}
}

func (w *world) agent(name string, computer computers.Known) string {
	w.t.Helper()
	w.approve(computer)
	made, err := w.agents.Create(w.t.Context(), w.acme, w.bo, agents.Details{ID: newID(), Name: name, ComputerID: computer.ID})
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

func (w *world) ticket(projectID string) string {
	w.t.Helper()
	made, err := w.tickets.Create(w.t.Context(), w.acme, w.ana, projectID, newID(), "Do it", "", tickets.Todo)
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

// change does what a change of a ticket will do: it locks the person and the project first.
func (w *world) change(personID string, step func(tx pgx.Tx) error) error {
	return w.log.Save(context.Background(), w.acme, func(tx pgx.Tx) error {
		if _, err := members.Lock(context.Background(), tx, w.acme, personID); err != nil {
			return err
		}
		if _, err := tx.Exec(context.Background(), "SELECT 1 FROM projects WHERE id = $1 FOR UPDATE", w.app); err != nil {
			return err
		}
		return step(tx)
	})
}

// approve allows agents of this computer to work on every project that exists so far.
func (w *world) approve(computer computers.Known) {
	w.t.Helper()
	w.exec(`INSERT INTO approved_folders (computer_id, workspace_id, project_id, approval_id, folder)
		SELECT $1, workspace_id, id, gen_random_uuid(), 'app' FROM projects ON CONFLICT (computer_id, project_id) DO UPDATE SET removed_at = NULL`, computer.ID)
}

// transactor is the pool, or a transaction, which then begins a smaller one inside.
type transactor interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// yes is to what a run of this agent would be right now.
func (w *world) yes(ticketID, agentID, personID string) *tickets.Yes {
	return w.yesIn(w.pool, ticketID, agentID, personID)
}

// yesIn is the same inside a change. Whoever holds one connection of the pool and asks for another waits
// forever once everybody does that.
func (w *world) yesIn(db transactor, ticketID, agentID, personID string) *tickets.Yes {
	yes := tickets.Yes{AgentID: agentID, Minutes: mostMinutes, Cost: mostCost, Tool: "claude"}
	db.QueryRow(context.Background(), `SELECT c.id::text FROM agents AS a JOIN computers AS c ON c.id = a.computer_id
		WHERE a.id::text = $1 AND c.disconnected_at IS NULL`, agentID).Scan(&yes.ComputerID) // without one, it stays empty
	pgx.BeginFunc(context.Background(), db, func(tx pgx.Tx) error {
		text, err := textFor(context.Background(), tx, w.acme, ticketID, agentID, personID)
		if err == nil {
			yes.Text, err = text.mark()
		}
		return err // without a text, it's no yes
	})
	return &yes
}

func (w *world) start(ticketID, agentID, personID string) (run Run, err error) {
	projectID := w.text("SELECT project_id::text FROM tickets WHERE id = $1", ticketID)
	err = w.change(personID, func(tx pgx.Tx) error {
		run, err = w.runs.Start(context.Background(), tx, Order{w.acme, ticketID, projectID, agentID, personID, w.yesIn(tx, ticketID, agentID, personID)})
		return err
	})
	return run, err
}

// stop does what tickets.StopRun does, but leaves the ticket where it is.
func (w *world) stop(ctx context.Context, personID, runID string) (run Run, err error) {
	err = w.log.Save(ctx, w.acme, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, w.acme, personID); err != nil {
			return err
		}
		if _, err := w.runs.MayStop(ctx, tx, w.acme, personID, runID); err != nil {
			return err
		}
		_, changed, err := w.runs.StopRun(ctx, tx, w.acme, personID, runID)
		if err == nil && changed {
			err = record(ctx, tx, w.acme, runID)
		}
		if err == nil {
			run, err = one(ctx, tx, "WHERE id = $1", runID)
		}
		return err
	})
	return run, err
}

// waiting starts a run of Ana with Claude on a new ticket.
func (w *world) waiting() Run {
	w.t.Helper()
	run, err := w.start(w.ticket(w.app), w.claude, w.ana)
	if err != nil {
		w.t.Fatal(err)
	}
	return run
}

func (w *world) question() Question { return Question{1, w.asked.Add(1)} }

func (w *world) taking() Taking {
	return Taking{Question: w.question(), Claim: newID(), Projects: []string{w.app}, Places: 2}
}

// hear asks for a computer that names these runs.
func (w *world) hear(computer computers.Known, runs ...string) ([]string, bool, error) {
	return w.runs.Hear(context.Background(), computer, Holds{Question: w.question(), Runs: runs})
}

func (w *world) working() Run {
	w.t.Helper()
	waits := w.waiting()
	run, err := w.runs.Take(w.t.Context(), w.laptop, w.taking())
	if err != nil || run == nil || run.ID != waits.ID {
		w.t.Fatalf("took %+v, %v", run, err)
	}
	return *run
}

func (w *world) now(run Run) Run {
	w.t.Helper()
	now, err := one(w.t.Context(), w.pool, "WHERE id = $1", run.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return now
}

func (w *world) expect(run Run, state State, reason string) Run {
	w.t.Helper()
	now := w.now(run)
	if now.State != state || now.Reason != reason {
		w.t.Errorf("it is %s %q, want %s %q", now.State, now.Reason, state, reason)
	}
	return now
}

func (w *world) check() {
	w.t.Helper()
	if err := w.runs.Check(w.t.Context()); err != nil {
		w.t.Error(err)
	}
}

func (w *world) quiet(run Run, minutes int) {
	w.t.Helper()
	w.exec("UPDATE runs SET heard_at = heard_at - make_interval(mins => $2), taken_at = taken_at - make_interval(mins => $2) WHERE id = $1", run.ID, minutes)
}

func newID() string {
	id := pgtype.UUID{Valid: true}
	rand.Read(id.Bytes[:])
	return id.String()
}

var good = Result{State: Finished, Branch: "agent/APP-1-1", Commit: "abc", Version: "2.1.358", Model: "m", Cost: 1.5, CostKnown: true, Summary: &Summary{
	Said: "Changed: a\n\u202eTested: b" + strings.Repeat("é", 9000), Ran: 9, Commands: []Command{{Text: "1"}, {Text: "2"}, {Text: "3"}, {Text: "4"}, {Text: "5"}, {Text: "go\ntest", Failed: true}}}}

func TestARunsLife(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	waits := w.waiting()
	if waits.State != Waiting || waits.Number != 1 || waits.StarterID != w.ana || waits.ComputerID != "" || waits.TakenAt != nil {
		t.Errorf("%+v", waits)
	}
	if _, more, err := w.hear(w.laptop); err != nil || !more {
		t.Errorf("something waits: %v, %v", more, err)
	}
	taken, err := w.runs.Take(t.Context(), w.laptop, w.taking())
	if err != nil || taken == nil || taken.ID != waits.ID || taken.State != Working || taken.ComputerID != w.laptop.ID || taken.TakenAt == nil {
		t.Fatalf("%+v, %v", taken, err)
	}
	if err := w.runs.Confirm(t.Context(), w.laptop, taken.ID); err != nil {
		t.Error(err)
	}
	if stop, more, err := w.hear(w.laptop, taken.ID); err != nil || len(stop) > 0 || more {
		t.Errorf("stop %v, more %v, %v", stop, more, err)
	}
	before := w.text("SELECT count(*)::text FROM events WHERE kind = $1", Changed)
	for range 2 { // the second time, the first answer got lost
		ended, err := w.runs.End(t.Context(), w.laptop, taken.ID, good)
		if err != nil || ended.State != Finished || ended.Late || ended.EndedAt == nil || ended.Branch != good.Branch || ended.Cost != 1.5 || !ended.CostKnown {
			t.Errorf("%+v, %v", ended, err)
		}
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, waits.TicketID)
	if err != nil || list[0].Summary == nil {
		t.Fatalf("%+v, %v", list, err)
	}
	// A trick with the reading direction is gone, the lines stay, and what is too long is cut, never refused.
	if sum := list[0].Summary; !strings.HasPrefix(sum.Said, "Changed: a\nTested: b") || utf8.RuneCountInString(sum.Said) != 8000 || !sum.Cut || sum.Ran != 9 ||
		len(sum.Commands) != 5 || sum.Commands[4] != (Command{"go test", true}) {
		t.Errorf("%+v", sum)
	}
	// The first one is about the new ticket.
	if before != "2" || w.text("SELECT count(*)::text FROM events WHERE kind = $1", Changed) != "3" {
		t.Error("taking and ending should each tell the pages once")
	}
	other := good
	other.State, other.Cost = Failed, 9
	if ended, err := w.runs.End(t.Context(), w.laptop, taken.ID, other); err != nil || ended.State != Finished || ended.Cost != 1.5 {
		t.Errorf("another result later: %+v, %v", ended, err)
	}
	// The next try is a new run.
	again, err := w.start(waits.TicketID, w.claude, w.bo)
	if err != nil || again.Number != 2 || again.ID == waits.ID {
		t.Errorf("%+v, %v", again, err)
	}
	if list, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, waits.TicketID); err != nil || len(list) != 2 || list[0].ID != again.ID {
		t.Errorf("%+v, %v", list, err)
	}
	w.forbid(w.bo+" see", true)
	if _, err := w.runs.OfTicket(t.Context(), w.acme, w.bo, waits.TicketID); !errors.Is(err, ErrNotFound) {
		t.Errorf("someone who can't see the ticket: %v", err)
	}
}

func TestStartIsRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	if _, err := w.start(run.TicketID, w.claude, w.ana); !errors.Is(err, ErrOpen) {
		t.Errorf("while one works: %v", err)
	}
	if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.start(run.TicketID, w.claude, w.ana); !errors.Is(err, ErrStillStopping) {
		t.Errorf("while it stops: %v", err)
	}
	ticket := w.ticket(w.app)
	for _, who := range []string{w.ana + " use", w.ana + " see", w.bo + " see"} {
		w.forbid(who, true)
		if _, err := w.start(ticket, w.claude, w.ana); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("without a right: %v", err)
		}
		w.forbid(who, false)
	}
	if _, err := w.start(ticket, newID(), w.ana); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("an unknown agent: %v", err)
	}
	if _, err := w.agents.Archive(t.Context(), w.acme, w.bo, w.claude); err != nil {
		t.Fatal(err)
	}
	if _, err := w.start(ticket, w.claude, w.ana); !errors.Is(err, ErrAgentArchived) {
		t.Errorf("an archived agent: %v", err)
	}
}

// The public page promises this: an agent works on one ticket at a time, and the oldest one comes first.
func TestWhatAComputerCanTake(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other, stranger := w.computer(w.bo), w.computer(w.ana)
	w.approve(other)
	none := func(what string, computer computers.Known, taking Taking) {
		t.Helper()
		if run, err := w.runs.Take(t.Context(), computer, taking); run != nil || err != nil {
			t.Errorf("%s: %+v, %v", what, run, err)
		}
	}
	first, second := w.waiting(), w.waiting()
	none("another computer", other, w.taking())
	none("someone else's computer", stranger, w.taking())
	none("no approved project", w.laptop, Taking{Question: w.question(), Claim: newID(), Projects: []string{w.project("WEB"), "x"}, Places: 2})
	none("no place", w.laptop, Taking{Question: w.question(), Claim: newID(), Projects: []string{w.app}})
	if _, err := w.runs.Take(t.Context(), w.laptop, Taking{Question: w.question(), Claim: "x"}); !errors.Is(err, ErrInvalidClaim) {
		t.Errorf("a bad claim: %v", err)
	}
	for _, who := range []string{w.ana + " use", w.ana + " see", w.bo + " see"} {
		w.forbid(who, true)
		none("a lost right", w.laptop, w.taking())
		w.forbid(who, false)
	}

	taking := w.taking()
	for range 2 { // asking again gives the same run
		if run, err := w.runs.Take(t.Context(), w.laptop, taking); err != nil || run == nil || run.ID != first.ID {
			t.Fatalf("the oldest first: %+v, %v", run, err)
		}
	}
	if _, err := w.runs.Take(t.Context(), other, taking); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer with this claim: %v", err)
	}
	none("the agent is busy", w.laptop, w.taking())

	// Two agents can work at the same time, and a third waits, whatever the computer says.
	for _, name := range []string{"Second", "Third"} {
		if _, err := w.start(w.ticket(w.app), w.agent(name, w.laptop), w.ana); err != nil {
			t.Fatal(err)
		}
	}
	many := Taking{Question: w.question(), Claim: newID(), Projects: []string{w.app}, Places: 100}
	if run, err := w.runs.Take(t.Context(), w.laptop, many); err != nil || run == nil {
		t.Fatalf("a second agent: %v, %v", run, err)
	}
	many.Claim = newID()
	none("too many", w.laptop, many)

	// The agent moves to another computer. Nobody said yes to that one, so its waiting run doesn't start.
	if _, err := w.runs.End(t.Context(), w.laptop, first.ID, good); err != nil {
		t.Fatal(err)
	}
	move := agents.Change{ComputerID: &agents.Edit{From: w.laptop.ID, To: other.ID}}
	if _, err := w.agents.Change(t.Context(), w.acme, w.bo, w.claude, move); err != nil {
		t.Fatal(err)
	}
	if run, err := w.runs.Take(t.Context(), other, w.taking()); err != nil || run != nil || w.now(second).State != Waiting {
		t.Errorf("after the move: %+v, %v", run, err)
	}
	w.exec("UPDATE computers SET disconnected_at = now() WHERE id = $1", w.laptop.ID)
	if run, err := w.runs.Take(t.Context(), w.laptop, w.taking()); run != nil || !errors.Is(err, computers.ErrDisconnected) {
		t.Errorf("a disconnected computer: %+v, %v", run, err)
	}
}

// The public page promises this: everybody who may use an agent can stop it.
func TestStop(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.waiting()
	if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Stopped, ByPerson)

	run = w.working()
	w.forbid(w.ana+" see", true)
	if _, err := w.stop(t.Context(), w.ana, run.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("someone who can't see it: %v", err)
	}
	w.forbid(w.ana+" see", false)
	w.forbid(w.ana+" use", true)
	if _, err := w.stop(t.Context(), w.ana, run.ID); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("someone who can't use it: %v", err)
	}
	w.forbid(w.bo+" use", true) // but it's Bo's computer
	if stopped, err := w.stop(t.Context(), w.bo, run.ID); err != nil || !stopped.Stopping || stopped.State != Working {
		t.Errorf("the computer's owner: %+v, %v", stopped, err)
	}
	// The first one who asks counts.
	if err := w.change(w.ana, func(tx pgx.Tx) error {
		return w.runs.StopTicket(t.Context(), tx, w.acme, w.ana, run.TicketID, false, run.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if who := w.text("SELECT stop_asked_by::text FROM runs WHERE id = $1", run.ID); who != w.bo {
		t.Error("another person counts as the one who stopped it")
	}
	if err := w.runs.Confirm(t.Context(), w.laptop, run.ID); !errors.Is(err, ErrOver) {
		t.Errorf("starting after a stop: %v", err)
	}
	if stop, _, err := w.hear(w.laptop, run.ID); err != nil || !slices.Equal(stop, []string{run.ID}) {
		t.Errorf("the computer must hear it: %v, %v", stop, err)
	}
	if _, err := w.runs.End(t.Context(), w.laptop, run.ID, Result{State: Stopped, Reason: "other"}); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Stopped, ByPerson)
	if again, err := w.stop(t.Context(), w.bo, run.ID); err != nil || again.State != Stopped {
		t.Errorf("stopping once more: %+v, %v", again, err)
	}
	w.forbid(w.ana+" use", false)
	w.forbid(w.bo+" use", false)

	// Ana may use the agent. She neither started this run nor owns the computer.
	bos, err := w.start(w.ticket(w.app), w.claude, w.bo)
	if err != nil {
		t.Fatal(err)
	}
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken == nil || taken.ID != bos.ID {
		t.Fatal(taken, err)
	}
	if stopped, err := w.stop(t.Context(), w.ana, bos.ID); err != nil || !stopped.Stopping {
		t.Errorf("someone else who may use it: %+v, %v", stopped, err)
	}
	if _, err := w.runs.End(t.Context(), w.laptop, bos.ID, Result{State: Stopped, Reason: "other"}); err != nil {
		t.Fatal(err)
	}

	// Taking the agent off the ticket does the same.
	waits, works := w.waiting(), Run{}
	leave := func(run Run) {
		t.Helper()
		if err := w.change(w.ana, func(tx pgx.Tx) error {
			return w.runs.StopTicket(t.Context(), tx, w.acme, w.ana, run.TicketID, false, run.ID)
		}); err != nil {
			t.Fatal(err)
		}
	}
	leave(waits)
	w.expect(waits, Stopped, ByPerson)
	leave(waits) // nothing is open
	works = w.working()
	leave(works)
	if !w.now(works).Stopping {
		t.Error("it doesn't stop")
	}
}

func TestAComputerThatIsGone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	w.quiet(run, 5)
	w.check()
	w.expect(run, Working, "")
	w.runs.started = time.Now() // a server that just started waits too
	w.quiet(run, 5)
	w.check()
	w.expect(run, Working, "")
	w.runs.started = time.Now().Add(-time.Hour)
	w.check()
	w.expect(run, Interrupted, ConnectionLost)

	if stop, _, err := w.hear(w.laptop, run.ID); err != nil || !slices.Equal(stop, []string{run.ID}) {
		t.Errorf("it must stop: %v, %v", stop, err)
	}
	if err := w.runs.Confirm(t.Context(), w.laptop, run.ID); !errors.Is(err, ErrOver) {
		t.Errorf("starting it now: %v", err)
	}
	for range 2 {
		if ended, err := w.runs.End(t.Context(), w.laptop, run.ID, good); err != nil || ended.State != Interrupted || ended.Reason != ConnectionLost || !ended.Late || ended.Branch != good.Branch {
			t.Errorf("a late result: %+v, %v", ended, err)
		}
	}

	// A computer that comes back without knowing its run, for example after a crash.
	run = w.working()
	if _, _, err := w.hear(w.laptop); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Interrupted, ComputerForgotIt)

	run = w.working()
	claim := w.text("SELECT claim::text FROM runs WHERE id = $1", run.ID)
	if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: w.question(), Claims: []string{claim}}); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Working, "") // it only doesn't know the answer yet
	if _, _, err := w.hear(w.computer(w.bo)); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Working, "") // another computer
	if _, _, err := w.hear(w.laptop); err != nil {
		t.Fatal(err)
	}
	w.expect(run, Interrupted, ComputerForgotIt)
}

func TestHearingKeepsItAlive(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	for name, say := range map[string]func() error{
		"hear": func() error {
			_, _, err := w.hear(w.laptop, run.ID)
			return err
		},
		"confirm": func() error { return w.runs.Confirm(t.Context(), w.laptop, run.ID) },
	} {
		w.quiet(run, 10)
		if err := say(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		w.check()
		w.expect(run, Working, "")
	}
	// Another computer can't do anything with it, not even find out that it exists.
	stranger := w.computer(w.ana)
	w.quiet(run, 10)
	if stop, _, err := w.hear(stranger, run.ID); err != nil || !slices.Equal(stop, []string{run.ID}) {
		t.Errorf("%v, %v", stop, err)
	}
	if err := w.runs.Confirm(t.Context(), stranger, run.ID); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if _, err := w.runs.End(t.Context(), stranger, run.ID, good); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	w.check()
	w.expect(run, Interrupted, ConnectionLost)
}

// Server and runner sleep on the same laptop, and the server looks first when it wakes up.
func TestAServerThatSlept(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	w.check()
	sleep := func() {
		w.quiet(run, 60)
		w.runs.checked = w.runs.checked.Add(-time.Hour)
	}
	sleep()
	w.check()
	w.check()
	w.expect(run, Working, "")
	if stop, _, err := w.hear(w.laptop, run.ID); err != nil || len(stop) > 0 {
		t.Errorf("the agent can't go on: %v, %v", stop, err)
	}

	// This time, the computer doesn't come back.
	sleep()
	w.check()
	w.expect(run, Working, "")
	w.runs.started = w.runs.started.Add(-7 * time.Minute)
	w.check()
	w.expect(run, Interrupted, ConnectionLost)
}

func TestLostRights(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		reason string
		lose   func(w *world) error
	}{
		"use":      {NoRight, func(w *world) error { w.forbid(w.ana+" use", true); return nil }},
		"see":      {NoRight, func(w *world) error { w.forbid(w.bo+" see", true); return nil }},
		"archived": {AgentArchived, func(w *world) error { _, err := w.agents.Archive(t.Context(), w.acme, w.bo, w.claude); return err }},
		"starter": {NoRight, func(w *world) error {
			w.exec("UPDATE members SET removed_at = now() WHERE user_id = $1", w.ana)
			return nil
		}},
		"owner": {AgentArchived, func(w *world) error {
			return w.workspaces.Remove(t.Context(), workspaces.Workspace{ID: w.acme, Role: workspaces.Owner}, w.ana, w.bo)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			works, waits := w.working(), w.waiting()
			w.check()
			w.expect(works, Working, "")
			w.expect(waits, Waiting, "")
			if err := test.lose(w); err != nil {
				t.Fatal(err)
			}
			w.check()
			w.expect(waits, Stopped, test.reason)
			if now := w.expect(works, Working, test.reason); !now.Stopping {
				t.Error("the working one isn't asked to stop")
			}
			if run, err := w.runs.Take(t.Context(), w.laptop, w.taking()); run != nil {
				t.Errorf("%+v, %v", run, err)
			}
			w.quiet(works, 7)
			w.check()
			w.expect(works, Interrupted, test.reason)
		})
	}
}

// The agent may still work on a computer that was disconnected for good while it was offline.
func TestADisconnectedComputerKeepsItsTime(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	if err := w.computers.Disconnect(t.Context(), w.acme, w.bo, w.laptop.ID); err != nil {
		t.Fatal(err)
	}
	w.check()
	if now := w.expect(run, Working, ComputerGone); !now.Stopping {
		t.Error("it isn't asked to stop")
	}
	if _, err := w.start(run.TicketID, w.claude, w.ana); !errors.Is(err, ErrStillStopping) {
		t.Errorf("a second run: %v", err)
	}
	w.quiet(run, 7)
	w.check()
	w.expect(run, Interrupted, ComputerGone)
}

func TestResultsThatCantBe(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	for name, change := range map[string]func(*Result){
		"waiting":       func(r *Result) { r.State = Waiting },
		"no state":      func(r *Result) { r.State = "" },
		"negative cost": func(r *Result) { r.Cost = -1 },
		"no number":     func(r *Result) { r.Cost = math.NaN() },
		"huge cost":     func(r *Result) { r.Cost = 1e7 },
		"long":          func(r *Result) { r.Detail = strings.Repeat("x", 501) },
		"two lines":     func(r *Result) { r.Branch = "a\nb" },
		"turned around": func(r *Result) { r.Branch = "agent/\u202egnp.x" },
		"hidden":        func(r *Result) { r.Commit = "ab\u200bc" },
		"not text":      func(r *Result) { r.Reason = "\xff" },
		"not text too":  func(r *Result) { r.Detail = "\xff" },
	} {
		result := good
		change(&result)
		if _, err := w.runs.End(t.Context(), w.laptop, run.ID, result); !errors.Is(err, ErrInvalidResult) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.expect(run, Working, "")

	// People read these, so what they can't see goes away, and the result isn't lost because of it.
	result := good
	result.Detail, result.Model, result.Version = "It\nended \u202eylbab\u202c\u200b well\x1b[31m", "m\x00", "2\u2066"
	ended, err := w.runs.End(t.Context(), w.laptop, run.ID, result)
	if err != nil || ended.Detail != "It ended ylbab well[31m" || ended.Model != "m" || ended.Version != "2" {
		t.Errorf("%+v, %v", ended, err)
	}
}

// A question that the computer wrote before it took a run knows nothing about it, however late it
// arrives, and also if it's the first one to arrive.
func TestALateQuestion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.waiting()
	taking := w.taking()
	taking.Question = Question{2, 10}
	run, err := w.runs.Take(t.Context(), w.laptop, taking)
	if err != nil || run == nil {
		t.Fatal(run, err)
	}
	w.quiet(*run, 3)
	for _, old := range []Question{{2, 9}, {2, 10}, {1, 99}} { // the last one is from before a restart
		if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: old}); err != nil {
			t.Fatal(err)
		}
		w.expect(*run, Working, "")
	}
	for _, none := range []Question{{}, {1, 0}, {0, 1}, {-1, 5}} {
		if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: none}); !errors.Is(err, ErrNoQuestion) {
			t.Errorf("%+v: %v", none, err)
		}
		if _, err := w.runs.Take(t.Context(), w.laptop, Taking{Question: none, Claim: newID()}); !errors.Is(err, ErrNoQuestion) {
			t.Errorf("%+v: %v", none, err)
		}
	}
	w.expect(*run, Working, "")
	if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: Question{3, 1}}); err != nil { // it started again
		t.Fatal(err)
	}
	w.expect(*run, Interrupted, ComputerForgotIt)
}

// Recording an event locks the counter, which comes last. Whoever does it too early hears it at once,
// and not only on the day when a run ends at the same moment.
func TestOnlyBeforeRecording(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	works, ticket := w.working(), w.ticket(w.app)
	steps := map[string]func(tx pgx.Tx) error{
		"start": func(tx pgx.Tx) error {
			_, err := w.runs.Start(t.Context(), tx, Order{w.acme, ticket, w.app, w.claude, w.ana, w.yesIn(tx, ticket, w.claude, w.ana)})
			return err
		},
		"stop": func(tx pgx.Tx) error {
			return w.runs.StopTicket(t.Context(), tx, w.acme, w.ana, works.TicketID, false, works.ID)
		},
	}
	for name, step := range steps {
		if err := w.change(w.ana, func(tx pgx.Tx) error {
			if err := record(t.Context(), tx, w.acme, works.ID); err != nil {
				return err
			}
			return step(tx)
		}); !errors.Is(err, ErrTooLate) {
			t.Errorf("%s after recording: %v", name, err)
		}
	}
	for name, step := range steps {
		if err := w.change(w.ana, func(tx pgx.Tx) error { return errors.Join(step(tx), record(t.Context(), tx, w.acme, works.ID)) }); err != nil {
			t.Errorf("%s before recording: %v", name, err)
		}
	}
}

// In the right order, a ticket's change and the end of its run never wait for each other in a circle.
func TestTicketAgainstEnd(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for range 40 {
		run := w.working()
		var group sync.WaitGroup
		group.Go(func() {
			if err := w.change(w.ana, func(tx pgx.Tx) error {
				return errors.Join(w.runs.StopTicket(t.Context(), tx, w.acme, w.ana, run.TicketID, false, run.ID), record(t.Context(), tx, w.acme, run.ID))
			}); err != nil {
				t.Error(err)
			}
		})
		group.Go(func() {
			if _, err := w.runs.End(t.Context(), w.laptop, run.ID, good); err != nil {
				t.Error(err)
			}
		})
		group.Wait()
		w.expect(run, Finished, "")
	}
}

// Someone who can't see the ticket gets the same answer as for a run that doesn't exist, and as fast.
func TestStopDoesntWaitForAHiddenRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	err := w.change(w.bo, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT 1 FROM runs WHERE id = $1 FOR UPDATE", run.ID); err != nil {
			return err
		}
		w.forbid(w.ana+" see", true)
		ctx, over := context.WithTimeout(t.Context(), 3*time.Second)
		defer over()
		if _, err := w.stop(ctx, w.ana, run.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("a hidden run: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// She loses the sight of it while she waits for the lock.
	w.forbid(w.ana+" see", false)
	stopped := make(chan error, 1)
	if err := w.change(w.bo, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT 1 FROM runs WHERE id = $1 FOR UPDATE", run.ID); err != nil {
			return err
		}
		go func() { _, err := w.stop(t.Context(), w.ana, run.ID); stopped <- err }()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if w.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0" {
				w.forbid(w.ana+" see", true)
				return nil
			}
		}
		return errors.New("she never waited")
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; !errors.Is(err, ErrNotFound) {
		t.Errorf("a run that was hidden meanwhile: %v", err)
	}
	if w.now(run).Stopping {
		t.Error("it stops")
	}
}

// A computer has already chosen a run, and waits for a change to the agent that is just being saved.
func TestTheAgentChangesMeanwhile(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other := w.computer(w.bo)
	w.approve(other)
	for name, update := range map[string]string{
		"moved":    "UPDATE agents SET computer_id = '" + other.ID + "'",
		"archived": "UPDATE agents SET archived_at = now()",
	} {
		run := w.waiting()
		type answer struct {
			run *Run
			err error
		}
		answers := make(chan answer, 1)
		err := w.change(w.bo, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), update); err != nil {
				return err
			}
			go func() {
				run, err := w.runs.Take(t.Context(), w.laptop, w.taking())
				answers <- answer{run, err}
			}()
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
				if w.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0" {
					return nil
				}
			}
			return errors.New("the computer never waited")
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := <-answers; got.run != nil || got.err != nil {
			t.Errorf("%s: it took %+v, %v", name, got.run, got.err)
		}
		w.expect(run, Waiting, "")
		w.exec("UPDATE agents SET computer_id = $1, archived_at = NULL", w.laptop.ID)
		w.exec("DELETE FROM runs")
	}
}

// Asking again never gives "nothing" while the first question takes the last run.
func TestTheSameClaimManyTimes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for range 60 {
		waits, taking := w.waiting(), w.taking()
		var group sync.WaitGroup
		for i := range 6 {
			group.Go(func() {
				if run, err := w.runs.Take(t.Context(), w.laptop, taking); err != nil || run == nil || run.ID != waits.ID {
					t.Errorf("question %d: %+v, %v", i, run, err)
				}
			})
		}
		group.Wait()
		if _, err := w.runs.End(t.Context(), w.laptop, waits.ID, good); err != nil || t.Failed() {
			t.Fatal(err)
		}
	}
}

// The report can be sent before the server ends the run, and be saved after it. It still counts as late.
func TestAReportInTheMomentOfTheEnd(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	w.quiet(run, 7)
	if err := w.runs.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE runs SET ended_at = ended_at + interval '1 hour' WHERE id = $1", run.ID)
	if _, err := w.runs.End(t.Context(), w.laptop, run.ID, good); err != nil {
		t.Fatal(err)
	}
	if after := w.text("SELECT (reported_at > ended_at)::text FROM runs WHERE id = $1", run.ID); after != "true" || !w.now(run).Late {
		t.Errorf("after the end: %s, %+v", after, w.now(run))
	}
}

// A hundred times, two connections of a computer and two people do everything at the same moment.
func TestTwoAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	both := func(one, two func() error) (first, second error) {
		var group sync.WaitGroup
		group.Go(func() { first = one() })
		group.Go(func() { second = two() })
		group.Wait()
		return first, second
	}
	other := w.computer(w.bo)
	w.approve(other)
	for round := range 100 {
		ticket := w.ticket(w.app)
		start := func(who string) func() error {
			return func() error { _, err := w.start(ticket, w.claude, who); return err }
		}
		one, two := both(start(w.ana), start(w.bo))
		if (one == nil) == (two == nil) || !errors.Is(errors.Join(one, two), ErrOpen) {
			t.Fatalf("two starts: %v, %v", one, two)
		}

		// Two questions, with the same claim or with two.
		claims := []string{newID(), newID()}
		if round%2 == 0 {
			claims[1] = claims[0]
		}
		var runs [2]*Run
		take := func(i int) func() error {
			return func() (err error) {
				runs[i], err = w.runs.Take(t.Context(), w.laptop, Taking{Question: w.question(), Claim: claims[i], Projects: []string{w.app}, Places: 2})
				return err
			}
		}
		if one, two = both(take(0), take(1)); one != nil || two != nil {
			t.Fatalf("two takes: %v, %v", one, two)
		}
		if got := (runs[0] != nil) && (runs[1] != nil); got != (round%2 == 0) || runs[0] == nil && runs[1] == nil {
			t.Fatalf("round %d: %+v and %+v", round, runs[0], runs[1])
		}
		run := runs[0]
		if run == nil {
			run = runs[1]
		}

		// Stop, or a lost connection, against the end.
		against := func() error { _, err := w.stop(t.Context(), w.ana, run.ID); return err }
		if round%4 > 1 {
			w.quiet(*run, 7)
			against = func() error { return w.runs.Check(t.Context()) }
		}
		if one, two = both(against, func() error { _, err := w.runs.End(t.Context(), w.laptop, run.ID, good); return err }); one != nil || two != nil {
			t.Fatalf("%v, %v", one, two)
		}
		now := w.now(*run)
		if now.State != Finished && !(round%4 > 1 && now.State == Interrupted && now.Late) || now.Branch != good.Branch {
			t.Fatalf("it ended as %+v", now)
		}

		// The agent moves while its old computer takes the next run.
		if round%10 == 0 {
			if err := start(w.ana)(); err != nil {
				t.Fatal(err)
			}
			move := func(from, to computers.Known) error {
				_, err := w.agents.Change(t.Context(), w.acme, w.bo, w.claude, agents.Change{ComputerID: &agents.Edit{From: from.ID, To: to.ID}})
				return err
			}
			var here, there *Run
			one, two = both(func() error { return move(w.laptop, other) }, func() (err error) {
				here, err = w.runs.Take(t.Context(), w.laptop, w.taking())
				return err
			})
			there, err := w.runs.Take(t.Context(), other, w.taking())
			if one != nil || two != nil || err != nil || there != nil { // nobody said yes to the other one
				t.Fatalf("%v %v %v: %+v and %+v", one, two, err, here, there)
			}
			if err := move(other, w.laptop); err != nil {
				t.Fatal(err)
			}
			if here == nil {
				if here, err = w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || here == nil {
					t.Fatalf("back on the laptop: %+v, %v", here, err)
				}
			}
			if _, err := w.runs.End(t.Context(), w.laptop, here.ID, good); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Everyone does something random at once, answers get lost, and computers forget. Nothing may wait in
// a circle, and an agent never works twice, not even for the computers themselves.
func TestChaos(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.runs.silence = 400 * time.Millisecond
	desktop := w.computer(w.bo)
	machines := []computers.Known{w.laptop, desktop}
	// holding is what a real runner has on its disk. Every question names all of it.
	type holding struct {
		mu           sync.Mutex
		count        int64
		runs, claims map[string]bool
	}
	helpers := []string{w.claude, w.agent("Second", desktop)}
	var list []string
	for range 4 {
		list = append(list, w.ticket(w.app))
	}
	ctx, over := context.WithTimeout(t.Context(), 6*time.Second)
	defer over()
	var mu sync.Mutex
	active := map[string]string{} // by ticket, the run that a pretend agent works on right now
	counts := map[string]int{}
	fine := func(err error) bool {
		for _, known := range []error{nil, ErrOpen, ErrStillStopping, ErrOver, ErrNotAllowed, ErrNeedsYes, ErrStopNeedsYes, agents.ErrChangedMeanwhile} {
			if err == known || known != nil && errors.Is(err, known) {
				return true
			}
		}
		return ctx.Err() != nil
	}
	report := func(what string, err error) {
		mu.Lock()
		counts[what]++
		mu.Unlock()
		if !fine(err) {
			t.Errorf("%s: %v", what, err)
			over()
		}
	}
	var group sync.WaitGroup
	again := func(step func(pick *mathrand.Rand)) {
		seed := mathrand.Uint64()
		group.Go(func() {
			pick := mathrand.New(mathrand.NewPCG(seed, 1))
			for ctx.Err() == nil {
				step(pick)
				time.Sleep(time.Duration(pick.IntN(8)) * time.Millisecond)
			}
		})
	}
	people := []string{w.ana, w.bo}
	for range 2 {
		again(func(pick *mathrand.Rand) {
			_, err := w.start(list[pick.IntN(4)], helpers[pick.IntN(2)], people[pick.IntN(2)])
			report("start", err)
		})
	}
	again(func(pick *mathrand.Rand) {
		person, ticket := people[pick.IntN(2)], list[pick.IntN(4)]
		if pick.IntN(6) == 0 {
			var seen string // what this person agrees to stop
			if open, err := one(ctx, w.pool, "WHERE ticket_id = $1 AND ended_at IS NULL", ticket); err == nil {
				seen = open.ID
			}
			report("leave", w.change(person, func(tx pgx.Tx) error { return w.runs.StopTicket(ctx, tx, w.acme, person, ticket, false, seen) }))
		}
		if open, err := one(ctx, w.pool, "WHERE ticket_id = $1 AND ended_at IS NULL", ticket); err == nil && pick.IntN(4) == 0 {
			_, err := w.stop(ctx, person, open.ID)
			report("stop", err)
		}
	})
	again(func(pick *mathrand.Rand) {
		from, to := machines[pick.IntN(2)], machines[pick.IntN(2)]
		_, err := w.agents.Change(ctx, w.acme, w.bo, helpers[pick.IntN(2)], agents.Change{ComputerID: &agents.Edit{From: from.ID, To: to.ID}})
		report("move", err)
	})
	again(func(*mathrand.Rand) { report("check", w.runs.Check(ctx)) })
	for _, computer := range machines {
		holds := &holding{runs: map[string]bool{}, claims: map[string]bool{}}
		ask := func(change func()) Holds {
			holds.mu.Lock()
			defer holds.mu.Unlock()
			if change != nil {
				change()
			}
			holds.count++
			return Holds{Question: Question{1, holds.count}, Runs: slices.Collect(maps.Keys(holds.runs)), Claims: slices.Collect(maps.Keys(holds.claims))}
		}
		again(func(pick *mathrand.Rand) { // it only listens, and some of its questions arrive late
			asks := ask(nil)
			time.Sleep(time.Duration(pick.IntN(120)) * time.Millisecond)
			_, _, err := w.runs.Hear(ctx, computer, asks)
			report("listen", err)
		})
		for range 2 { // two places
			again(func(pick *mathrand.Rand) {
				taking := w.taking()
				taking.Question = ask(func() { holds.claims[taking.Claim] = true }).Question
				run, err := w.runs.Take(ctx, computer, taking)
				if err == nil && pick.IntN(3) == 0 { // the answer got lost
					run, err = w.runs.Take(ctx, computer, taking)
				}
				report("take", err)
				// A real runner would go on with this claim. Here, nothing arrives late after an answer.
				ask(func() {
					delete(holds.claims, taking.Claim)
					if run != nil {
						holds.runs[run.ID] = true
					}
				})
				if err != nil || run == nil {
					return
				}
				defer ask(func() { delete(holds.runs, run.ID) }) // after End has got its answer, or if it forgets the run
				asked := time.Now()                              // the runner counts from before its question
				if err := w.runs.Confirm(ctx, computer, run.ID); err != nil {
					report("confirm", err)
					if !errors.Is(err, ErrOver) {
						return
					}
				} else {
					mu.Lock()
					if other := active[run.TicketID]; other != "" {
						t.Errorf("runs %s and %s work on one ticket", other, run.ID)
					}
					active[run.TicketID] = run.ID
					mu.Unlock()
					silent := pick.IntN(4) == 0 // the connection is lost, so it gives up in time
					for end := time.Now().Add(time.Duration(pick.IntN(500)) * time.Millisecond); silent || time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
						if ctx.Err() != nil || time.Since(asked) > w.runs.silence*5/8 {
							break
						}
						if !silent {
							now := time.Now()
							stop, _, err := w.runs.Hear(ctx, computer, ask(nil))
							report("hear", err)
							if err != nil || slices.Contains(stop, run.ID) {
								break
							}
							asked = now
						}
					}
					mu.Lock()
					delete(active, run.TicketID)
					mu.Unlock()
					if pick.IntN(4) == 0 {
						return // it never tells the result
					}
				}
				_, err = w.runs.End(ctx, computer, run.ID, good)
				report("end", err)
			})
		}
	}
	group.Wait()
	// How much happens in this time depends on the machine, so it's only logged. Calm tests above cover each end.
	t.Log(counts)
	t.Log(w.text("SELECT coalesce(string_agg(state || ' ' || n, ', '), 'no runs') FROM (SELECT state, count(*) AS n FROM runs GROUP BY state) AS s"))

	// Afterwards, everything comes to an end.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if w.text("SELECT count(*)::text FROM runs WHERE state = 'working' AND heard_at >= clock_timestamp() - make_interval(secs => $1)", w.runs.silence.Seconds()) == "0" {
			break
		}
		if time.Now().After(end) {
			t.Fatal("waiting for the last working run to fall silent")
		}
	}
	w.check()
	if open := w.text("SELECT count(*)::text FROM runs WHERE state = 'working'"); open != "0" {
		t.Errorf("%s runs work for ever", open)
	}
}

// Only an approved folder brings work. Taking it back on the page counts at once, also if the computer
// still names the project because it hasn't heard of it.
func TestOnlyWithAnApprovedFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.waiting()
	w.project("OTHER")
	w.approve(w.laptop)
	needs := func() bool {
		list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0].NeedsFolder
	}
	if needs() {
		t.Error("it says that no folder is approved")
	}
	for what, sql := range map[string]string{
		"taken back":             "UPDATE approved_folders SET removed_at = now()",
		"never there":            "DELETE FROM approved_folders",
		"only another project's": "DELETE FROM approved_folders WHERE project_id = '" + w.app + "'",
	} {
		w.exec(sql)
		if got, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || got != nil {
			t.Errorf("%s: %+v, %v", what, got, err)
		}
		if !needs() {
			t.Errorf("%s: it doesn't say so", what)
		}
		before, err := w.runs.Hint(t.Context(), w.laptop)
		w.exec("DELETE FROM approved_folders")
		w.approve(w.laptop)
		if after, second := w.runs.Hint(t.Context(), w.laptop); err != nil || second != nil || after == before {
			t.Errorf("%s: the computer doesn't hear that the folder is approved now: %q, %v, %v", what, after, err, second)
		}
	}

	// The folder is taken back while the computer is taking the run.
	taken := make(chan *Run, 1)
	if err := w.log.Save(t.Context(), w.acme, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT 1 FROM computers WHERE id = $1 FOR UPDATE", w.laptop.ID); err != nil {
			return err
		}
		go func() {
			got, err := w.runs.Take(t.Context(), w.laptop, w.taking())
			if err != nil {
				t.Error(err)
			}
			taken <- got
		}()
		for start := time.Now(); time.Since(start) < 10*time.Second; time.Sleep(10 * time.Millisecond) {
			if w.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0" {
				_, err := tx.Exec(t.Context(), "UPDATE approved_folders SET removed_at = now()")
				return err
			}
		}
		return errors.New("it never waited")
	}); err != nil {
		t.Fatal(err)
	}
	if got := <-taken; got != nil {
		t.Errorf("it got %+v", got)
	}
}

// Taking an approval back stops a working run, but a waiting one only waits.
func TestTakingTheApprovalBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	works := w.working()
	other := w.agent("Codex", w.laptop)
	waits, err := w.start(w.ticket(w.app), other, w.ana)
	if err != nil {
		t.Fatal(err)
	}
	w.check()
	if w.now(works).Stopping {
		t.Fatal("it stops although the folder is approved")
	}
	w.exec("UPDATE approved_folders SET removed_at = now()")
	w.check()
	if now := w.now(works); !now.Stopping || now.Reason != FolderRemoved {
		t.Errorf("%+v", now)
	}
	if stop, _, err := w.hear(w.laptop, works.ID); err != nil || len(stop) != 1 {
		t.Errorf("the computer hears %v, %v", stop, err)
	}
	if now := w.now(waits); now.State != Waiting {
		t.Errorf("%+v", now)
	}
}

// The yes was for one computer. If the agent has another one now, the run waits for a new yes.
func TestAnotherComputerNeedsAnotherYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	desktop := w.computer(w.bo)
	w.approve(desktop)
	run := w.waiting()
	move := func(to string) {
		w.exec("UPDATE agents SET computer_id = $2 WHERE id = $1", w.claude, to)
	}
	shown := func() bool {
		t.Helper()
		list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0].ComputerChanged
	}
	move(desktop.ID)
	if taken, err := w.runs.Take(t.Context(), desktop, w.taking()); err != nil || taken != nil || !shown() {
		t.Errorf("the desktop got %+v, %v", taken, err)
	}
	w.approve(w.laptop)
	move(w.laptop.ID)
	if shown() {
		t.Error("it is back on the first computer")
	}
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken == nil {
		t.Errorf("the laptop got %+v, %v", taken, err)
	}

	// Without a connected computer, the question says that it works on the one that the owner chooses.
	old := w.computer(w.bo)
	other := w.agent("Codex", old)
	w.exec("UPDATE computers SET disconnected_at = now() WHERE id = $1", old.ID)
	if _, err := w.start(w.ticket(w.app), other, w.ana); err != nil {
		t.Fatal(err)
	}
	set := func(to computers.Known) { w.exec("UPDATE agents SET computer_id = $2 WHERE id = $1", other, to.ID) }
	set(desktop)
	w.check() // from now on it's the desktop, and no third one
	third := w.computer(w.bo)
	w.approve(third)
	set(third)
	if taken, err := w.runs.Take(t.Context(), third, w.taking()); err != nil || taken != nil {
		t.Errorf("the third got %+v, %v", taken, err)
	}
	set(desktop)
	if taken, err := w.runs.Take(t.Context(), desktop, w.taking()); err != nil || taken == nil {
		t.Errorf("the desktop got %+v, %v", taken, err)
	}
}

// In an archived project nothing starts, and what works is asked to stop.
func TestAnArchivedProjectStopsItsRuns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	works := w.working()
	waits, err := w.start(w.ticket(w.app), w.agent("Codex", w.laptop), w.ana)
	if err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE channels SET name = 'shop', archived_at = now() WHERE id = (SELECT home_channel_id FROM projects WHERE id = $1)", w.app)
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken != nil {
		t.Errorf("before the check: %+v, %v", taken, err)
	}
	w.check()
	if now := w.now(waits); now.State != Stopped || now.Reason != ProjectArchived {
		t.Errorf("%+v", now)
	}
	if now := w.now(works); !now.Stopping || now.Reason != ProjectArchived {
		t.Errorf("%+v", now)
	}
	good := good
	good.State, good.Work = Stopped, &Work{Folder: "APP-1-1", Saved: true, Files: 2}
	if now, err := w.runs.End(t.Context(), w.laptop, works.ID, good); err != nil || now.State != Stopped || now.Reason != ProjectArchived || now.Work == nil || now.Work.Files != 2 {
		t.Errorf("%+v, %v", now, err)
	}
}

func TestAWaitingRunSaysUntilWhenTheComputerPauses(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.waiting()
	says := func(until *time.Time) *time.Time {
		t.Helper()
		if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: w.question(), PausedUntil: until}); err != nil {
			t.Fatal(err)
		}
		list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0].PausedUntil
	}
	soon, past := time.Now().Add(time.Hour).Truncate(time.Second), time.Now().Add(-time.Hour)
	if got := says(&soon); got == nil || !got.Equal(soon) {
		t.Errorf("paused until %v", got)
	}
	if got := says(&past); got != nil {
		t.Errorf("it still pauses until %v", got)
	}
	says(&soon)
	if got := says(nil); got != nil {
		t.Errorf("it goes on, but pauses until %v", got)
	}
}

func TestATicketNeedsAttention(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	needs := func(run Run, want bool, when string) {
		t.Helper()
		ticket, err := w.tickets.Get(t.Context(), w.acme, run.TicketID, w.bo)
		if err != nil || ticket.NeedsAttention != want {
			t.Errorf("%s: %v, %v", when, ticket.NeedsAttention, err)
		}
	}
	give := func(run Run) { // as the page does it before the start
		w.exec("UPDATE tickets SET agent_id = $2, assignee_id = NULL WHERE id = $1", run.TicketID, run.AgentID)
	}
	run := w.waiting()
	give(run)
	needs(run, false, "it waits")
	if _, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil {
		t.Fatal(err)
	}
	needs(run, false, "it works")
	if _, err := w.runs.End(t.Context(), w.laptop, run.ID, Result{State: Failed, Reason: "error"}); err != nil {
		t.Fatal(err)
	}
	needs(run, true, "it has failed")
	w.exec("UPDATE tickets SET agent_id = NULL, assignee_id = $2 WHERE id = $1", run.TicketID, w.bo)
	needs(run, false, "a person took the ticket")
	give(run)
	w.exec("UPDATE tickets SET status = 'backlog' WHERE id = $1", run.TicketID)
	needs(run, false, "somebody moved the ticket")
	w.exec("UPDATE tickets SET status = 'in_progress' WHERE id = $1", run.TicketID)
	if _, err := w.start(run.TicketID, run.AgentID, w.ana); err != nil {
		t.Fatal(err)
	}
	needs(run, false, "the next run waits")
}

// An agent starts on a blocked ticket only when nothing open blocks it any more. If someone blocks the
// ticket later, a run that works goes on.
func TestABlockedTicketWaits(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.waiting()
	block := func(by string) {
		w.exec("INSERT INTO ticket_links (workspace_id, ticket_id, kind, other_id) VALUES ($1, $2, 'blocks', $3)", w.acme, by, run.TicketID)
	}
	take := func() *Run {
		t.Helper()
		taken, err := w.runs.Take(t.Context(), w.laptop, w.taking())
		if err != nil {
			t.Fatal(err)
		}
		return taken
	}
	hint := func() string {
		t.Helper()
		hint, err := w.runs.Hint(t.Context(), w.laptop)
		if err != nil {
			t.Fatal(err)
		}
		return hint
	}
	first, second := w.ticket(w.app), w.ticket(w.app)
	block(first)
	block(second)
	if taken := take(); taken != nil {
		t.Errorf("the computer got a run on a blocked ticket: %+v", taken)
	}
	// The computer can also have chosen the run a moment before someone blocks the ticket.
	if taken, _, err := w.runs.take(t.Context(), w.laptop, w.taking(), run); err != nil || taken != nil {
		t.Errorf("a moment later, it got %+v, %v", taken, err)
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
	if err != nil || len(list) != 1 || list[0].Blocked == nil || len(list[0].Blocked.By) != 2 || list[0].Blocked.Unseen {
		t.Fatalf("the ticket says %+v, %v", list, err)
	}
	offer, err := w.runs.Preview(t.Context(), w.acme, w.ana, w.ticket(w.app), w.claude, "", nil)
	if err != nil || offer.Blocked != nil {
		t.Errorf("another ticket is blocked too: %+v, %v", offer.Blocked, err)
	}

	w.exec("UPDATE tickets SET status = 'done' WHERE id = $1", first)
	before := hint()
	if taken := take(); taken != nil {
		t.Errorf("one ticket still blocks it, but the computer got %+v", taken)
	}
	w.exec("UPDATE tickets SET status = 'cancelled' WHERE id = $1", second)
	if hint() == before {
		t.Error("the computer doesn't hear that the ticket is free")
	}
	if taken := take(); taken == nil || taken.ID != run.ID {
		t.Fatalf("nothing blocks it any more, but the computer got %+v", taken)
	}
	w.exec("UPDATE tickets SET status = 'todo' WHERE id = $1", first)
	stop, _, err := w.hear(w.laptop, run.ID)
	if err != nil || len(stop) != 0 {
		t.Errorf("a run that works should go on: %v, %v", stop, err)
	}
	w.check()
	w.expect(run, Working, "")
}

// The computer says its owner's limits, and the question names them. The server only shows them.
func TestTheQuestionNamesTheComputersLimits(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ticket := w.ticket(w.app)
	says := func(limits *Limits, minutes int, cost float64) {
		t.Helper()
		if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: w.question(), Limits: limits}); err != nil {
			t.Fatal(err)
		}
		if offer, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticket, w.claude, "", nil); err != nil || offer.Minutes != minutes || offer.Cost != cost {
			t.Errorf("%d minutes, US$%v, %v", offer.Minutes, offer.Cost, err)
		}
	}
	says(nil, 60, 10) // an older runner
	says(&Limits{Minutes: 120, Cost: 25}, 120, 25)
	if _, err := w.start(ticket, w.claude, w.ana); !errors.Is(err, ErrNeedsYes) { // this yes is to 60 minutes and US$10
		t.Errorf("a yes to other limits starts it: %v", err)
	}
	says(&Limits{Minutes: 60, Cost: 10}, 60, 10)
	if run, err := w.start(ticket, w.claude, w.ana); err != nil || run.MostMinutes != 60 || run.MostCost != 10 {
		t.Errorf("%+v, %v", run, err)
	}
	for _, bad := range []Limits{{0, 10}, {60, 0}, {-1, 10}, {60, -1}, {100_000, 10}, {60, 100_000}} {
		if _, _, err := w.runs.Hear(t.Context(), w.laptop, Holds{Question: w.question(), Limits: &bad}); !errors.Is(err, ErrBadLimits) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

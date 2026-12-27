package runs

import (
	"strconv"
	"strings"
	"testing"
)

// waits returns the runs that wait for this person, such as "APP-1 run 1".
func (w *world) waits(personID string) string {
	w.t.Helper()
	list, err := w.withRuns().Awaiting(w.t.Context(), w.acme, personID)
	if err != nil {
		w.t.Fatal(err)
	}
	var all []string
	for _, one := range list {
		if one.Description != "" || one.Since.IsZero() || one.AgentName != "Claude" {
			w.t.Errorf("%+v", one)
		}
		words := "APP-" + strconv.Itoa(one.Number) + " run " + strconv.Itoa(one.Run)
		if one.Question != "" {
			words += " asks " + one.Question
		}
		if one.Ended != "" {
			words += " " + one.Ended
		}
		all = append(all, words)
	}
	return strings.Join(all, ", ")
}

// Ana may use Bo's agent, and started the run.
func TestRunsThatWait(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
	expect := func(when, want string) {
		t.Helper()
		if got := w.waits(w.ana); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	expect("at the start", "")
	first := w.inReview()
	expect("one result", "APP-1 run 1")
	if got := w.waits(w.bo); got != "" {
		t.Errorf("Bo didn't start it: %q", got)
	}
	w.exec("UPDATE tickets SET place = 'bbbbbbbbb' WHERE id = $1", first.TicketID) // the next one takes the old place
	second := w.inReview()
	expect("the one that waits longest is first", "APP-1 run 1, APP-2 run 1")
	w.exec("UPDATE tickets SET priority = 'high' WHERE id = $1", second.TicketID)
	expect("an important one", "APP-2 run 1, APP-1 run 1")
	if no := w.accept(w.ana, second, "abc"); no != "" {
		t.Fatal(no)
	}
	expect("after she accepted it", "APP-1 run 1")

	// Each of these takes the last one away, and the next line brings it back.
	w.exec("INSERT INTO channels (workspace_id, name, private, archived_at) VALUES ($1, 'secret', true, NULL), ($1, 'old', false, now())", w.acme)
	for _, one := range []struct{ when, away, back, id string }{
		{"somebody moved the ticket", "UPDATE tickets SET status = 'todo' WHERE id = $1", "UPDATE tickets SET status = 'in_review' WHERE id = $1", first.TicketID},
		{"a person has the ticket", "UPDATE tickets SET agent_id = NULL, assignee_id = creator_id WHERE id = $1", "UPDATE tickets AS t SET assignee_id = NULL, agent_id = r.agent_id FROM runs AS r WHERE r.ticket_id = t.id AND t.id = $1", first.TicketID},
		{"the work isn't saved", `UPDATE runs SET work = jsonb_set(work, '{Saved}', 'false') WHERE id = $1`, `UPDATE runs SET work = jsonb_set(work, '{Saved}', 'true') WHERE id = $1`, first.ID},
		{"the agent is archived", "UPDATE agents SET archived_at = now() WHERE id = $1", "UPDATE agents SET archived_at = NULL WHERE id = $1", w.claude},
		{"she may not use the agent any more", "DELETE FROM agent_users WHERE agent_id = $1", "INSERT INTO agent_users (workspace_id, agent_id, user_id) SELECT workspace_id, agent_id, starter_id FROM runs WHERE agent_id = $1 LIMIT 1", w.claude},
		{"the channel is archived", "UPDATE projects SET home_channel_id = (SELECT id FROM channels WHERE name = 'old') WHERE id = $1", "UPDATE projects SET home_channel_id = (SELECT id FROM channels WHERE name = 'general') WHERE id = $1", w.app},
		{"she can't see the channel", "UPDATE projects SET home_channel_id = (SELECT id FROM channels WHERE name = 'secret') WHERE id = $1", "UPDATE projects SET home_channel_id = (SELECT id FROM channels WHERE name = 'general') WHERE id = $1", w.app},
	} {
		w.exec(one.away, one.id)
		expect(one.when, "")
		w.exec(one.back, one.id)
		expect("undone: "+one.when, "APP-1 run 1")
	}

	newer, err := w.start(first.TicketID, w.claude, w.ana)
	if err != nil {
		t.Fatal(err)
	}
	expect("a newer run", "")
	if _, err := w.stop(t.Context(), w.ana, newer.ID); err != nil {
		t.Fatal(err)
	}
	expect("it ended before any computer took it", "APP-1 run 1")

	w.exec("UPDATE tickets SET place = 'ccccccccc' WHERE id = $1", second.TicketID)
	asks := w.paused()
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", asks.TicketID, asks.AgentID)
	question := w.text("SELECT text FROM run_questions WHERE run_id = $1", asks.ID)
	expect("a question comes first", "APP-3 run 1 asks "+question+", APP-1 run 1")
	if got := w.waits(w.bo); got != "" {
		t.Errorf("Bo didn't start it: %q", got)
	}
	if err := w.answer(w.ana, asks, 1, "The older one"); err != nil {
		t.Fatal(err)
	}
	expect("after her answer", "APP-1 run 1")
}

// The ticket stays in progress with an agent that has ended, so it must wait for somebody.
func TestRunsThatEndedWithoutAResult(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
	expect := func(when, want string) {
		t.Helper()
		if got := w.waits(w.ana); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	run := w.working()
	w.exec("UPDATE tickets SET agent_id = $2, status = 'in_progress' WHERE id = $1", run.TicketID, run.AgentID)
	expect("while it works", "")
	w.end(run, Result{State: Failed, Reason: "crashed"})
	expect("it failed", "APP-1 run 1 failed")
	if got := w.waits(w.bo); got != "" {
		t.Errorf("Bo didn't start it: %q", got)
	}
	w.exec("DELETE FROM agent_users WHERE agent_id = $1", w.claude)
	expect("she may not use the agent any more", "APP-1 run 1 failed")
	w.exec("UPDATE agents SET archived_at = now() WHERE id = $1", w.claude)
	expect("the agent is archived", "APP-1 run 1 failed")
	w.exec("UPDATE tickets SET agent_id = NULL, assignee_id = creator_id WHERE id = $1", run.TicketID)
	expect("a person has the ticket", "")
	w.exec("UPDATE tickets SET agent_id = $2, assignee_id = NULL, status = 'backlog' WHERE id = $1", run.TicketID, run.AgentID)
	expect("somebody put it back", "")
}

// Ana starts the runs, and Bo owns the computer. So only he can decide, but both hear about it.
func TestWhoHearsAboutACommand(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	expect := func(when, inbox, waits string) {
		t.Helper()
		w.check()
		if got := w.text("SELECT coalesce(string_agg(u.name, ', ' ORDER BY u.name), '') FROM inbox_items AS i JOIN users AS u ON u.id = i.user_id WHERE i.kind = 'run_asks'"); got != inbox {
			t.Errorf("%s: %q find it in the inbox, want %q", when, got, inbox)
		}
		if got := w.waits(w.bo); got != waits {
			t.Errorf("%s: %q waits for Bo, want %q", when, got, waits)
		}
		if got := w.waits(w.ana); strings.Contains(got, "asks") { // her stopped runs wait for her too
			t.Errorf("%s: %q waits for Ana", when, got)
		}
	}
	asks := func() Run {
		t.Helper()
		run := w.wantsCommand()
		w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, w.claude)
		return run
	}
	run := asks()
	expect("a request", "Bo", "APP-1 run 1 asks pnpm add zod")
	if err := w.decide(w.bo, run, 1, AllowOnce); err != nil {
		t.Fatal(err)
	}
	expect("after his yes", "", "")
	w.stop(t.Context(), w.bo, run.ID)

	w.exec("UPDATE tickets SET place = 'bbbbbbbbb' WHERE id = $1", run.TicketID)
	run = asks()
	expect("another request", "Bo", "APP-2 run 1 asks pnpm add zod")
	w.exec("UPDATE run_questions SET until = clock_timestamp() WHERE run_id = $1", run.ID)
	expect("after its time", "", "")
	w.stop(t.Context(), w.bo, run.ID)

	w.exec("UPDATE tickets SET place = 'ccccccccc' WHERE id = $1", run.TicketID)
	run = asks()
	w.stop(t.Context(), w.ana, run.ID)
	expect("after a stop", "", "")
}

func TestTicketAwaitsDecisionForOtherReaders(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.inReview()
	check := func(when string, want bool) {
		t.Helper()
		ticket, err := w.tickets.Get(t.Context(), w.acme, run.TicketID, w.bo)
		if err != nil || ticket.AwaitingDecision != want {
			t.Errorf("%s: %v, %v", when, ticket.AwaitingDecision, err)
		}
	}
	check("Bo didn't start the run", true)
	w.exec("UPDATE tickets SET status = 'todo' WHERE id = $1", run.TicketID)
	check("moved", false)
	w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
	newer, err := w.start(run.TicketID, w.claude, w.ana)
	if err != nil {
		t.Fatal(err)
	}
	check("sent back", false)
	if _, err := w.stop(t.Context(), w.ana, newer.ID); err != nil {
		t.Fatal(err)
	}
	check("the newer run stopped before it started", true)
	if no := w.accept(w.bo, run, "abc"); no != "" {
		t.Fatal(no)
	}
	w.exec("UPDATE tickets SET status = 'in_review' WHERE id = $1", run.TicketID)
	check("already accepted", false)
}

func TestOvernightQueue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
	run := w.waiting()
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, run.AgentID)
	check := func(waiting string) {
		t.Helper()
		list, err := w.withRuns().Awaiting(t.Context(), w.acme, w.ana)
		if err != nil || len(list) != 1 || list[0].Waiting != waiting || !list[0].Since.Equal(run.CreatedAt) {
			t.Fatalf("want %s since start, got %+v, %v", waiting, list, err)
		}
	}
	check("turn")
	if got := w.waits(w.bo); got != "" {
		t.Fatalf("not the starter: %s", got)
	}
	w.exec("UPDATE approved_folders SET removed_at = now()")
	check("folder")
	w.approve(w.laptop)
	w.exec("UPDATE computers SET paused_until = now() + interval '1 hour'")
	check("day-limit")
}

func TestOvernightStop(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	w.exec("UPDATE tickets SET agent_id = $2, status = 'in_progress' WHERE id = $1", run.TicketID, run.AgentID)
	w.exec("UPDATE run_stretches SET taken_at = taken_at - interval '13 minutes' WHERE run_id = $1", run.ID)
	w.end(run, Result{State: Failed, Reason: "cost-limit"})
	list, err := w.withRuns().Awaiting(t.Context(), w.acme, w.ana)
	if err != nil || len(list) != 1 || list[0].Reason != "cost-limit" || list[0].Worked == nil || *list[0].Worked < 780 {
		t.Fatalf("missing limit or work time: %+v, %v", list, err)
	}
}

func TestOvernightConnectionLost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	w.exec("UPDATE tickets SET agent_id = $2, status = 'in_progress' WHERE id = $1", run.TicketID, run.AgentID)
	w.quiet(run, 240)
	w.check()
	w.expect(run, Interrupted, ConnectionLost)
	list, err := w.withRuns().Awaiting(t.Context(), w.acme, w.ana)
	if err != nil || len(list) != 1 || list[0].Reason != ConnectionLost || !list[0].Since.Equal(*w.now(run).EndedAt) {
		t.Fatalf("missing interruption or end time: %+v, %v", list, err)
	}
}

func TestAwaitingMissingTool(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec("INSERT INTO agent_users (workspace_id, agent_id, user_id) VALUES ($1, $2, $3)", w.acme, w.claude, w.ana)
	run := w.waiting()
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", run.TicketID, run.AgentID)
	w.exec("INSERT INTO computer_tools (computer_id, git, git_version, checked_at) VALUES ($1, 'ready', '', now())", w.laptop.ID)
	w.exec("INSERT INTO computer_coding_tools (computer_id, tool, state, version, key) VALUES ($1, 'claude', 'missing', '', 'unsupported')", w.laptop.ID)
	check := func(want string) {
		t.Helper()
		list, err := w.withRuns().Awaiting(t.Context(), w.acme, w.ana)
		if err != nil || len(list) != 1 || list[0].Waiting != want {
			t.Fatalf("want %s, got %+v, %v", want, list, err)
		}
	}
	check("missing-claude")
	w.exec("UPDATE computer_coding_tools SET state = 'ready', version = '2.1.400' WHERE computer_id = $1", w.laptop.ID)
	check("turn")
}

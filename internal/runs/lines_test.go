package runs

import (
	"slices"
	"strings"
	"testing"

	"workbench/internal/messages"
)

// said returns the agents' lines in a ticket's thread, oldest first, and which of them count as unread.
func (w *world) said(run Run) (lines, news []string) {
	w.t.Helper()
	rows, err := w.pool.Query(w.t.Context(), `
		SELECT m.text, m.quiet FROM messages AS m JOIN tickets AS t ON t.thread_id = m.thread_id
		WHERE t.id = $1 AND m.run_id = $2 AND m.notice ORDER BY m.number`, run.TicketID, run.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		var quiet bool
		if err := rows.Scan(&text, &quiet); err != nil {
			w.t.Fatal(err)
		}
		if lines = append(lines, text); !quiet {
			news = append(news, text)
		}
	}
	return lines, news
}

// told returns the lines in a person's inbox, newest first.
func (w *world) told(personID string) (lines []string) {
	w.t.Helper()
	page, err := messages.New(w.pool, w.log).Inbox(w.t.Context(), w.acme, personID, false, "")
	if err != nil {
		w.t.Fatal(err)
	}
	for _, item := range page.Items {
		if want := map[bool]string{true: "run_asks", false: "run_ended"}[strings.Contains(item.Text, " needs you on ")]; item.Kind != want || item.Message != nil || strings.Count(item.About, "/") != 2 {
			w.t.Errorf("a wrong item: %+v", item)
		}
		lines = append(lines, item.Text)
	}
	return lines
}

func (w *world) same(what string, got []string, want ...string) {
	w.t.Helper()
	if !slices.Equal(got, want) {
		w.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

func (w *world) end(run Run, result Result) {
	w.t.Helper()
	if _, err := w.runs.End(w.t.Context(), w.laptop, run.ID, result); err != nil {
		w.t.Fatal(err)
	}
}

// The public page promises this: an agent's start and end stand in the thread.
func TestAnAgentsLinesInTheThread(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)

	run := w.working()
	lines, news := w.said(run)
	w.same("at the start", lines, "Claude started on APP-1")
	w.same("the start is nobody's news", news)
	w.same("nor in the inbox", w.told(w.ana))
	result := good
	result.Detail, result.Work = "a secret from the log", &Work{Folder: "secret-folder", Files: 3, Saved: true}
	w.end(run, result)
	w.end(run, result) // the answer got lost
	w.check()
	lines, news = w.said(run)
	w.same("at the end", lines, "Claude started on APP-1", "Claude finished APP-1. 3 files changed")
	w.same("the end is news", news, "Claude finished APP-1. 3 files changed")
	w.same("the starter", w.told(w.ana), "Claude finished APP-1")
	w.same("the agent's owner", w.told(w.bo))

	// A number that can't be right stays out.
	if got := changedFiles(Run{State: Finished, Work: &Work{Files: 1e9}}); got != "" {
		t.Errorf("the line says %q", got)
	}

	failed := w.working()
	w.end(failed, Result{State: Failed, Reason: "no-start", Detail: "a secret", Work: &Work{Files: 1}})
	lines, _ = w.said(failed)
	w.same("after an error", lines, "Claude started on APP-2", "Claude failed on APP-2. 1 file changed")

	interrupted := w.working()
	w.quiet(interrupted, 60)
	w.check()
	w.end(interrupted, good) // too late, and it says nothing more
	lines, _ = w.said(interrupted)
	w.same("without its computer", lines, "Claude started on APP-3", "Claude was interrupted on APP-3")
	w.same("the starter", w.told(w.ana), "Claude was interrupted on APP-3", "Claude failed on APP-2", "Claude finished APP-1")

	// A run that nobody took has nothing to say.
	waits := w.waiting()
	if _, err := w.stop(t.Context(), w.bo, waits.ID); err != nil {
		t.Fatal(err)
	}
	w.check()
	lines, _ = w.said(waits)
	w.same("while it waited", lines)
}

func TestWhoHearsOfAStop(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	for _, by := range []string{w.ana, w.bo} {
		run := w.working()
		if _, err := w.stop(t.Context(), by, run.ID); err != nil {
			t.Fatal(err)
		}
		w.end(run, Result{State: Stopped})
	}
	w.same("only a stop by someone else", w.told(w.ana), "Claude was stopped on APP-2")
	w.same("whoever stopped it", w.told(w.bo))
}

func TestWhoGetsAnAgentsLine(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)

	// The starter leaves while the agent works. The thread still says how it ended, and nobody is told.
	left := w.working()
	w.exec("UPDATE members SET removed_at = now() WHERE user_id = $1", w.ana)
	w.end(left, good)
	lines, _ := w.said(left)
	w.same("without its starter", lines, "Claude started on APP-1", "Claude finished APP-1")
	w.exec("UPDATE members SET removed_at = NULL WHERE user_id = $1", w.ana)
	w.same("someone who had left", w.told(w.ana))

	// The channel becomes private, and the starter isn't in it.
	hidden := w.working()
	w.exec("UPDATE channels SET name = 'secret', private = true")
	w.exec("DELETE FROM channel_members WHERE user_id = $1", w.ana)
	w.end(hidden, good)
	w.same("someone who can't see the thread", w.told(w.ana))
	w.exec("UPDATE channels SET private = false")

	// Nothing is written in an archived channel, and the run ends anyway.
	archived := w.working()
	w.exec("UPDATE channels SET archived_at = now()")
	w.end(archived, good)
	w.expect(archived, Finished, "")
	lines, _ = w.said(archived)
	w.same("in an archived channel", lines, "Claude started on APP-3")
	w.same("the starter can still read there", w.told(w.ana), "Claude finished APP-3")
}

// A ticket can have its thread in another channel than its project. If the project's channel becomes
// private, the people in the thread can't see the ticket any more, and so nothing about its runs.
func TestAHiddenProjectSaysNothingInAPublicThread(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.working()
	home := w.text("SELECT home_channel_id::text FROM projects WHERE id = $1", w.app)
	w.exec("INSERT INTO channels (workspace_id, name, private) VALUES ($1, 'plans', true)", w.acme)
	w.exec("UPDATE projects SET home_channel_id = (SELECT id FROM channels WHERE name = 'plans') WHERE id = $1", w.app)
	w.end(run, good)
	w.expect(run, Finished, "")
	lines, _ := w.said(run)
	w.same("in the public thread", lines, "Claude started on APP-1")
	w.same("the starter, who can't see the project", w.told(w.ana))

	// The line from before stays, but it doesn't lead to the run any more.
	first := w.text("SELECT thread_id::text FROM tickets WHERE id = $1", run.TicketID)
	thread, err := messages.New(w.pool, w.log).Replies(t.Context(), w.acme, home, w.ana, first, 0)
	if err != nil || len(thread.Messages) != 1 || thread.Messages[0].Run != nil {
		t.Errorf("%+v, %v", thread.Messages, err)
	}
}

func TestAQuestionInTheInbox(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)

	// The starter hears about it until somebody answers, also if somebody else does.
	run := w.paused()
	w.check() // doesn't tell it twice
	w.same("while it waits", w.told(w.ana), "Claude needs you on APP-1")
	w.same("the agent's owner", w.told(w.bo))
	if err := w.answer(w.bo, run, 1, "The older one"); err != nil {
		t.Fatal(err)
	}
	w.same("after the answer", w.told(w.ana))

	// The computer couldn't go on with it. That is nobody's turn.
	again, err := w.runs.Take(t.Context(), w.laptop, w.goesOn())
	if err != nil || again == nil {
		t.Fatalf("%+v, %v", again, err)
	}
	if _, err := w.runs.Hold(t.Context(), w.laptop, run.ID, again.Stretch, "copy-changed"); err != nil {
		t.Fatal(err)
	}
	w.check()
	lines, _ := w.said(run)
	w.same("the thread", lines, "Claude started on APP-1", "Claude has a question on APP-1")
	w.same("after the hold", w.told(w.ana))

	// A run that is over needs nobody.
	other := newWorld(t)
	other.approve(other.laptop)
	run = other.paused()
	if _, err := other.stop(t.Context(), other.bo, run.ID); err != nil {
		t.Fatal(err)
	}
	other.check()
	other.same("after a stop", other.told(other.ana), "Claude was stopped on APP-1")
}

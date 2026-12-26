package runs

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/agents"
	"workbench/internal/skills"
)

func TestAgentEditsBetweenRuns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	skill := w.skill("tests")
	all := skills.New(w.pool, w.log)
	var previous, model string
	edit := func(number int, words, choice string) {
		t.Helper()
		_, err := w.agents.Change(ctx, w.acme, w.bo, w.claude, agents.Change{
			Instructions: &agents.Edit{From: previous, To: words},
			Model:        &agents.Edit{From: model, To: choice},
		})
		if err != nil {
			t.Fatal(err)
		}
		previous, model = words, choice
		if number > 1 {
			if _, err := all.Edit(ctx, w.acme, w.ana, skill, number-1, skills.Content{Description: "For tests", Instructions: words}, ""); err != nil {
				t.Fatal(err)
			}
		}
		w.give(skill, number)
	}
	start := func() Run {
		t.Helper()
		ticket := w.ticket(w.app)
		offer, err := w.runs.Preview(ctx, w.acme, w.ana, ticket, w.claude, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		var run Run
		if err := w.change(w.ana, func(tx pgx.Tx) (err error) {
			run, err = w.runs.Start(ctx, tx, Order{w.acme, ticket, w.app, w.claude, w.ana, &offer.Yes})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return run
	}
	check := func(run Run, version int, words, choice string) {
		t.Helper()
		got := w.now(run)
		text, err := w.runs.Sent(ctx, w.acme, w.ana, run.ID)
		if err != nil || got.AskedModel != choice || len(text.Parts) == 0 || text.Parts[0].Kind != "instructions" || text.Parts[0].Text != words ||
			len(text.Skills) != 1 || text.Skills[0].ID != skill || text.Skills[0].Number != version || text.Skills[0].TakenAway {
			t.Fatalf("%s: model %q, text %+v, %v", got.State, got.AskedModel, text, err)
		}
	}
	take := func(run Run) {
		t.Helper()
		got, err := w.runs.Take(ctx, w.laptop, w.goesOn())
		if err != nil || got == nil || got.ID != run.ID {
			t.Fatal(got, err)
		}
	}

	edit(1, "First", "haiku")
	first := start()
	w.exec("UPDATE tickets SET agent_id = $2 WHERE id = $1", first.TicketID, w.claude)
	edit(2, "Waiting", "sonnet")
	check(first, 1, "First", "haiku")
	take(first)
	edit(3, "Working", "opus")
	check(first, 1, "First", "haiku")
	if n, err := w.runs.FetchSkill(ctx, w.laptop, first.ID, skill); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := w.runs.Pause(ctx, w.laptop, first.ID, stretch(1, 1), which); err != nil {
		t.Fatal(err)
	}
	edit(4, "Paused", "fable")
	check(first, 1, "First", "haiku")
	if err := w.answer(w.bo, first, 1, "The older one"); err != nil {
		t.Fatal(err)
	}
	take(first)
	check(first, 1, "First", "haiku")
	w.end(first, stretch(2, 1))
	if _, err := w.runs.AddComment(ctx, w.acme, w.ana, first.ID, NewComment{ID: newID(), Text: "Try again"}); err != nil {
		t.Fatal(err)
	}
	continued := w.sentBack(w.ana, w.now(first))
	if continued.ContinuesID != first.ID {
		t.Fatal("did not continue the first run")
	}
	check(continued, 4, "Paused", "fable")
	check(start(), 4, "Paused", "fable")
	check(first, 1, "First", "haiku")
}

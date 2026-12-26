package runs

import (
	"testing"

	"workbench/internal/inbox"
	"workbench/internal/tickets"
)

func TestOnlyOutstandingWorkResumesAfterDaysAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	paused := w.paused()
	w.check()
	if err := w.answer(w.bo, paused, 1, "The older one"); err != nil {
		t.Fatal(err)
	}
	w.same("nothing left to answer", w.told(w.ana))
	if got := w.text("SELECT text FROM inbox_items WHERE user_id = $1 AND kind = 'run_answered' AND done_at IS NOT NULL", w.ana); got != "Bo answered on APP-1" {
		t.Errorf("done items: %q", got)
	}

	takenBack := w.waiting()
	if _, err := w.stop(ctx, w.bo, takenBack.ID); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE run_questions SET asked_at = asked_at - interval '4 days' WHERE run_id = $1", paused.ID)
	w.check()
	claim := w.goesOn()
	for range 2 {
		got, err := w.runs.Take(ctx, w.laptop, claim)
		if err != nil || got == nil || got.ID != paused.ID || got.Stretch != 2 {
			t.Fatalf("resume: %+v, %v", got, err)
		}
	}
	if _, err := w.runs.End(ctx, w.laptop, paused.ID, stretch(2, 1)); err != nil {
		t.Fatal(err)
	}
	if got, err := w.runs.Take(ctx, w.laptop, w.goesOn()); err != nil || got != nil {
		t.Fatalf("unexpected work: %+v, %v", got, err)
	}
}

func TestInboxNamesWhoSettledTheRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx := t.Context()
	result := w.inReview()
	if no := w.accept(w.bo, result, "abc"); no != "" {
		t.Fatal(no)
	}
	waiting := w.given()
	if _, err := w.stop(ctx, w.bo, waiting.ID); err != nil {
		t.Fatal(err)
	}
	w.check()
	items := []*inbox.Item{
		{Kind: tickets.RunEnded, About: aboutRun(result), Text: "Claude finished APP-1"},
		{Kind: tickets.RunEnded, About: aboutRun(waiting), Text: "Claude was stopped on APP-2"},
	}
	if err := w.withRuns().WithTitles(ctx, w.acme, w.ana, items); err != nil {
		t.Fatal(err)
	}
	if items[0].Text != "Claude finished APP-1: Do it. Bo accepted the result." || items[1].Text != "Claude was stopped on APP-2: Do it. Bo stopped the run." {
		t.Errorf("inbox: %q, %q", items[0].Text, items[1].Text)
	}
}

func TestExpiredApprovalInDoneItems(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.wantsCommand()
	w.check()
	w.exec("UPDATE run_questions SET until = clock_timestamp() WHERE run_id = $1", run.ID)
	w.check()
	w.same("no decision left", w.told(w.bo))
	if got := w.text("SELECT text FROM inbox_items WHERE user_id = $1 AND kind = 'run_answered' AND done_at IS NOT NULL", w.bo); got != "Nobody decided in time on APP-1. The request was refused" {
		t.Errorf("done items: %q", got)
	}
}

func TestWithdrawnWorkGoesStraightToDoneItems(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.given()
	if _, err := w.stop(t.Context(), w.bo, run.ID); err != nil {
		t.Fatal(err)
	}
	w.check()
	w.same("no work left", w.told(w.ana))
	if got := w.text("SELECT count(*)::text FROM inbox_items WHERE user_id = $1 AND kind = 'run_ended' AND done_at IS NOT NULL AND about = $2", w.ana, aboutRun(run)); got != "1" {
		t.Errorf("withdrawn run in done items: %s", got)
	}
}

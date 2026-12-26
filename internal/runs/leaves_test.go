package runs

import "testing"

func TestTheQuestionNamesAResultThatTheRunLeaves(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.inReview()
	leaves := func(continues string) *Left {
		t.Helper()
		offered, err := w.runs.Preview(t.Context(), w.acme, w.ana, run.TicketID, "", continues, nil)
		if err != nil {
			t.Fatal(err)
		}
		return offered.Leaves
	}
	if got := leaves(""); got == nil || got.AgentName != "Claude" || got.Branch != "agent/APP-1-1" || got.Number != 1 {
		t.Errorf("it would start without %+v", got)
	}
	w.exec("UPDATE runs SET work = jsonb_set(work, '{Files}', '0')")
	if got := leaves(""); got != nil {
		t.Errorf("no file changed, but it names %+v", got)
	}
	w.exec("UPDATE runs SET work = jsonb_set(work, '{Files}', '1')")
	if no := w.accept(w.ana, run, "abc"); no != "" {
		t.Fatal(no)
	}
	if got := leaves(""); got != nil {
		t.Errorf("somebody accepted it, but it names %+v", got)
	}
}

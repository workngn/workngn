package runs

import "testing"

func TestFirstTicketRefusal(t *testing.T) {
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.working()
	const detail = "It didn't start, because the project has no commit yet. The computer's owner can make the first one. Then retry."
	w.end(run, Result{State: Failed, Reason: "no-start", Detail: detail, CostKnown: true})
	if got := w.expect(run, Failed, "no-start"); got.Detail != detail || got.Work != nil {
		t.Errorf("ticket detail %q, work %+v", got.Detail, got.Work)
	}
	w.same("starter", w.told(w.ana), "Claude failed on APP-1")
	w.same("owner", w.told(w.bo))
}

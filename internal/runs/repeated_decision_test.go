package runs

import "testing"

func TestRepeatedRefusalAfterLostReply(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.wantsCommand()
	if err := w.decide(w.bo, run, 1, RefuseIt); err != nil {
		t.Fatal(err)
	}
	before := w.text("SELECT count(*)::text FROM events")
	if err := w.decide(w.bo, run, 1, RefuseIt); err != nil {
		t.Fatal(err)
	}
	if after := w.text("SELECT count(*)::text FROM events"); after != before {
		t.Error("the second refusal announced another decision")
	}
	if asked := w.asked1(run); asked.Decision != RefuseIt {
		t.Fatalf("decision = %q", asked.Decision)
	}
	next, err := w.runs.Take(t.Context(), w.laptop, w.goesOn())
	if err != nil || next == nil || next.ID != run.ID || next.Stretch != 2 {
		t.Fatalf("the next stretch: %+v, %v", next, err)
	}
}

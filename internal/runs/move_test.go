package runs

import "testing"

func TestMoveStopsWorkThatNeedsTheOldComputer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	paused := w.paused()
	waiting := w.waiting()
	if err := StopAfterMove(t.Context(), w.pool); err != nil {
		t.Fatal(err)
	}
	w.check()
	w.expect(waiting, Stopped, ComputerGone)
	w.expect(paused, Stopped, ComputerGone)
}

package runner

import (
	"context"
	"testing"

	"workbench/internal/runner/tool"
)

// Everything that the agent did arrives before the end, also if answers get lost on the way.
func TestTheWholeLogArrivesBeforeTheEnd(t *testing.T) {
	t.Parallel()
	q := &queue{run: oneRun, open: true, silent: 2}
	w, started := newWorker(t, q, t.TempDir())
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- w.work(ctx) }()
	a := <-started
	const count = 3*mostLines + 5
	for range count {
		a.events <- tool.Event{Kind: tool.Said, Text: "x"}
	}
	a.finish(tool.Finished)
	q.until(t, "it says how the run ended", func() bool { return len(q.ended) == 1 })
	stop()
	<-done
	seen := map[int]bool{}
	for _, line := range q.log {
		seen[line.Number] = true
	}
	if len(seen) != count || !seen[1] || !seen[count] {
		t.Errorf("%d different lines arrived", len(seen))
	}
}

func TestAnEndlessLogIsCut(t *testing.T) {
	t.Parallel()
	j := &journal{}
	for range 400 {
		j.add(tool.Event{Kind: tool.Output, Text: string(make([]byte, 32<<10))})
	}
	last := j.lines[len(j.lines)-1]
	if j.size > journalMax+33<<10 || last.Kind != "note" || last.Number != len(j.lines) {
		t.Errorf("%d bytes, the last line is %+v", j.size, last.Kind)
	}
}

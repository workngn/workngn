package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
)

func newPretend() *pretendAgent {
	return &pretendAgent{events: make(chan tool.Event), over: make(chan tool.End, 1)}
}

// ends waits for the end, and counts the events before it.
func ends(t *testing.T, a agent) (end tool.End, events int) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range a.Events() {
			events++
		}
		end = a.End()
	}()
	select {
	case <-done:
	case <-time.After(patient):
		t.Fatal("it never ends")
	}
	return end, events
}

// Preparing a copy can take minutes. Meanwhile, the worker must go on asking the server.
func TestPreparingBesideTheWorker(t *testing.T) {
	t.Parallel()
	inner, ready := newPretend(), make(chan struct{})
	a := startPreparing(t.Context(), func(_ context.Context, tell func(tool.Event)) (agent, error) {
		<-ready
		tell(tool.Event{Kind: tool.Note, Text: "Made a copy"})
		return inner, nil
	}) // returns at once
	close(ready)
	go func() {
		inner.events <- tool.Event{Kind: tool.Note}
		inner.finish(tool.Finished)
	}()
	if end, events := ends(t, a); end.State != tool.Finished || events != 2 {
		t.Errorf("%+v after %d events", end, events)
	}
}

func TestStoppingWhilePreparing(t *testing.T) {
	t.Parallel()
	a := startPreparing(t.Context(), func(ctx context.Context, _ func(tool.Event)) (agent, error) {
		<-ctx.Done()
		return nil, noCopy{ctx.Err()}
	})
	a.Stop()
	a.Stop()
	if end, _ := ends(t, a); end.State != tool.Stopped || end.Reason != tool.ByPerson || !end.Known() || end.Cost != 0 {
		t.Errorf("%+v", end)
	}
	// It can also start just before it hears of the stop. Then the agent itself has to stop.
	inner := newPretend()
	a = startPreparing(t.Context(), func(ctx context.Context, _ func(tool.Event)) (agent, error) { <-ctx.Done(); return inner, nil })
	a.Stop()
	if end, _ := ends(t, a); end.State != tool.Stopped {
		t.Errorf("%+v", end)
	}
	// And after the start, the stop goes straight to the agent.
	inner = newPretend()
	a = startPreparing(t.Context(), func(context.Context, func(tool.Event)) (agent, error) { return inner, nil })
	go func() { inner.events <- tool.Event{Kind: tool.Note}; a.Stop() }()
	if end, events := ends(t, a); end.State != tool.Stopped || events != 1 {
		t.Errorf("%+v after %d events", end, events)
	}
}

// A message can come before the agent has started. It isn't lost.
func TestAMessageWhilePreparing(t *testing.T) {
	t.Parallel()
	inner, ready := newPretend(), make(chan struct{})
	a := startPreparing(t.Context(), func(context.Context, func(tool.Event)) (agent, error) { <-ready; return inner, nil })
	if err := a.Say("1", "early"); err != nil {
		t.Fatal(err)
	}
	close(ready)
	go func() {
		inner.events <- tool.Event{Kind: tool.Note}
		inner.finish(tool.Finished)
	}()
	if ends(t, a); len(inner.said) != 1 || inner.said[0] != [2]string{"1", "early"} {
		t.Errorf("%q", inner.said)
	}
}

func TestPreparingFails(t *testing.T) {
	t.Parallel()
	for reason, err := range map[tool.Reason]error{"no-copy": noCopy{errors.New("/Users/ana/secret")}, "no-key": fmt.Errorf("start: %w", noKey{errNoPlace}), "own-workngn": fmt.Errorf("start: %w", area.ErrOpen), "no-start": errors.New("can't open /Users/ana/secret")} {
		a := startPreparing(t.Context(), func(context.Context, func(tool.Event)) (agent, error) { return nil, err })
		end, _ := ends(t, a)
		if end.State != tool.Failed || end.Reason != reason || !end.Known() || end.Detail != "" || end.Cost != 0 {
			t.Errorf("%+v", end)
		}
	}
}

// Every new Mac is like this, and the Mac app doesn't show what a terminal does. So the ticket itself says what to do.
func TestGitWithoutAName(t *testing.T) {
	w, project, git := aProject(t)
	if err := w.allow("APP", project, "yes"); err != nil {
		t.Fatal(err)
	}
	git("config", "--unset", "user.email")
	a, _ := w.begin(aRun)
	end, _ := ends(t, a)
	if end.State != tool.Failed || end.Reason != "no-start" || !end.Known() || end.Cost != 0 || !strings.Contains(end.Detail, "Git on its computer") ||
		!strings.Contains(end.Detail, "git config --global user.email") || len(end.Detail) > 400 || strings.Contains(end.Detail, project) {
		t.Errorf("%+v", end)
	}
}

// Without an agent, a run costs nothing. But if nobody knows whether Claude Code has started, the run
// keeps its whole US$10.
func TestAnUnclearStartKeepsItsCost(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		err    error
		counts float64
	}{
		"no program":         {errors.New("can't start"), 0},
		"the helper is lost": {fmt.Errorf("start: %w", process.ErrHelperLost), 10},
		"started before":     {process.ErrStartedBefore, 10},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			q := &queue{run: oneRun, open: true}
			w, _ := newWorker(t, q, t.TempDir())
			w.begin = func(ctx context.Context, _ string, _ api.RunForRunner, _ *journal) (agent, error) {
				return startPreparing(ctx, func(context.Context, func(tool.Event)) (agent, error) { return nil, one.err }), nil
			}
			ctx, stop := context.WithCancel(t.Context())
			done := make(chan error)
			go func() { done <- w.work(ctx) }()
			q.until(t, "it says how the run ended", func() bool { return len(q.ended) == 1 })
			stop()
			<-done
			d, err := w.spent.load()
			if err != nil || d.from("") != one.counts || q.ended[0].CostKnown != (one.counts == 0) {
				t.Errorf("counted %v, %v, told %+v", d.from(""), err, q.ended[0])
			}
		})
	}
}

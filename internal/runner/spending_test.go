package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

func TestTheLimitOfADay(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "spending.json")
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.Local)
	open := func() *spending { return &spending{path: path, now: func() time.Time { return now }} } // as after a restart
	if err := open().create(); err != nil {
		t.Fatal(err)
	}
	reserve := func(run string, limit float64, want bool) {
		t.Helper()
		if fits, err := open().reserve(run, limit); err != nil || fits != want {
			t.Errorf("%s: %v, %v", run, fits, err)
		}
	}
	for _, run := range []string{"a", "b", "c", "d", "e"} {
		reserve(run, 10, true)
	}
	reserve("f", 10, false)
	reserve("f", 0.01, false)
	if _, until, err := open().until(); err != nil || until == nil || !until.Equal(time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)) {
		t.Errorf("until %v, %v", until, err)
	}
	for run, cost := range map[string]float64{"a": 1.5, "b": 12, "x": 0} { // more than its limit counts too
		if err := open().settle(run, cost); err != nil {
			t.Error(err)
		}
	}
	reserve("f", 6, true) // 1.5 + 12 + 30 + 6 = 49.5
	reserve("g", 1, false)
	again := func(when string) { // the server hands out a run that has started here
		t.Helper()
		if fits, err := open().reserve("a", 0.1); fits || !errors.Is(err, errCounted) {
			t.Errorf("%s, the same run starts again: %v, %v", when, fits, err)
		}
	}
	again("on the same day")

	now = now.Add(10 * time.Hour) // the next day. A run from before still ends
	if err := open().settle("c", 5); err != nil {
		t.Error(err)
	}
	again("on the next day")
	if _, until, err := open().until(); err != nil || until != nil {
		t.Errorf("the next day begins with a pause until %v, %v", until, err)
	}
	for _, run := range []string{"g", "h", "i", "j", "k"} {
		reserve(run, 10, true)
	}
	now = now.Add(-10 * time.Hour) // the clock was set back
	reserve("l", 10, false)
	if _, until, err := open().until(); err != nil || until == nil || !until.Equal(time.Date(2026, 12, 26, 0, 0, 0, 0, time.Local)) {
		t.Errorf("until %v, %v", until, err)
	}
}

// Without knowing what today has cost, nothing starts. The computer says which file it is.
func TestAnUnreadableCount(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(path string) error{
		"missing":    os.Remove,
		"half":       func(path string) error { return os.WriteFile(path, []byte("{"), 0o600) },
		"empty":      func(path string) error { return os.WriteFile(path, nil, 0o600) },
		"below zero": func(path string) error { return os.WriteFile(path, []byte(`{"2026-12-24":{"a":-90}}`), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			folder := t.TempDir()
			path := filepath.Join(folder, "spending.json")
			work := func(ctx context.Context) (*queue, chan *pretendAgent, error) {
				q := &queue{run: oneRun, open: true}
				w, started := newWorker(t, q, folder)
				return q, started, w.work(ctx)
			}
			over, stop := context.WithCancel(t.Context())
			stop()
			if _, _, err := work(over); err != nil { // the first start makes the file
				t.Fatal(err)
			}
			if err := spoil(path); err != nil {
				t.Fatal(err)
			}
			q, started, err := work(t.Context())
			if err == nil || !strings.Contains(err.Error(), path) || len(q.claims) != 0 || len(started) != 0 {
				t.Errorf("%v, asked %d times, started %d", err, len(q.claims), len(started))
			}
			if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil { // what the message says
				t.Fatal(err)
			}
			if _, _, err := work(over); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestTwoRunsAtOnceAndPlaceForOne(t *testing.T) {
	t.Parallel()
	for range 50 {
		s := &spending{path: filepath.Join(t.TempDir(), "spending.json"), now: time.Now}
		if fits, err := s.reserve("before", 35); errors.Join(s.create(), err) == nil || fits {
			t.Fatal("it counts without a file")
		}
		if fits, err := s.reserve("before", 35); err != nil || !fits {
			t.Fatal(fits, err)
		}
		var wait sync.WaitGroup
		var fit [2]bool
		for i, run := range []string{"one", "two"} {
			wait.Go(func() { fit[i], _ = s.reserve(run, 10) })
		}
		wait.Wait()
		if fit[0] == fit[1] {
			t.Fatalf("both or none: %v", fit)
		}
	}
}

// A run without a known cost counts as its whole limit, also after a restart. Then the computer asks for
// no other run, and tells the server until when.
func TestAReachedLimitStartsNothing(t *testing.T) {
	t.Parallel()
	now := func() time.Time { return time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC) }
	midnight := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	folder := t.TempDir()
	path := filepath.Join(folder, "spending.json")
	spent := &spending{path: path, now: now}
	if err := spent.create(); err != nil {
		t.Fatal(err)
	}
	if fits, err := spent.reserve("before", 35); err != nil || !fits {
		t.Fatal(fits, err)
	}
	q := &queue{run: oneRun, open: true}
	w, started := newWorker(t, q, folder)
	w.spent.now = now
	var output strings.Builder
	w.say = func(format string, args ...any) { fmt.Fprintf(&output, format, args...) }
	during := make(chan float64, 1)
	begin := w.begin
	w.begin = func(ctx context.Context, home string, run api.RunForRunner, log *journal) (agent, error) {
		d, _ := spent.load()
		during <- d.from("") // the limit is on the disk before anything starts
		return begin(ctx, home, run, log)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- w.work(ctx) }()
	a := <-started
	if sum := <-during; sum != 45 {
		t.Errorf("at the start it counted %v", sum)
	}
	a.finish(tool.Finished) // with an unknown cost
	q.until(t, "it says that it pauses", func() bool { return len(q.ended) == 1 && q.paused != nil && q.paused.Equal(midnight) })
	if err := os.Rename(path, path+"-away"); err != nil { // while the runner is online
		t.Fatal(err)
	}
	q.until(t, "it still asks for nothing", func() bool { return q.paused == nil })
	q.mu.Lock()
	claims, asked := len(q.claims), q.asked
	q.mu.Unlock()
	q.until(t, "it goes on without a run", func() bool { return q.asked > asked+3 && len(q.claims) == claims })
	if err := os.Rename(path+"-away", path); err != nil {
		t.Fatal(err)
	}
	stop()
	<-done

	if !strings.Contains(output.String(), "another run") || !strings.Contains(output.String(), "Wait until") {
		t.Error(output.String())
	}

	again := &queue{run: oneRun, open: true}
	w, started = newWorker(t, again, folder)
	w.spent.now = now
	ctx, stop = context.WithCancel(t.Context())
	go func() { done <- w.work(ctx) }()
	again.until(t, "it asks what there is to do", func() bool { return again.asked > 3 })
	stop()
	<-done
	if len(started) != 0 || len(again.claims) != 0 || again.paused == nil || !again.paused.Equal(midnight) {
		t.Errorf("after a restart it started %d, asked %d times for a run, paused until %v", len(started), len(again.claims), again.paused)
	}
}

// A server that was taken over hands out the same run again, or names a tiny limit. The computer counts
// both properly, and says how the run ended, so that nobody waits for it.
func TestTheServerCannotHideWhatRunsCost(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	sum := func() float64 {
		d, err := (&spending{path: filepath.Join(folder, "spending.json"), now: time.Now}).load()
		if err != nil {
			t.Error(err)
		}
		return d.from("")
	}
	ask := func(cost float64, end *tool.End) (result api.RunResult, starts int) {
		q := &queue{run: oneRun, open: true, cost: cost}
		w, started := newWorker(t, q, folder)
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan error)
		go func() { done <- w.work(ctx) }()
		if end != nil {
			a := <-started
			starts++
			a.once.Do(func() { a.over <- *end; close(a.events) })
		}
		q.until(t, "it says how the run ended", func() bool { return len(q.ended) == 1 })
		stop()
		<-done
		return q.ended[0], starts + len(started)
	}
	if result, starts := ask(-1, nil); starts != 0 || result.State != api.RunResultStateFailed || sum() != 0 {
		t.Errorf("a limit below zero: started %d, %+v, counted %v", starts, result, sum())
	}
	if _, starts := ask(0.01, &tool.End{State: tool.Stopped}); starts != 1 || sum() != 10 {
		t.Errorf("a limit of one cent and an unknown cost: started %d, counted %v", starts, sum())
	}
	if result, starts := ask(10, nil); starts != 0 || result.State != api.RunResultStateFailed || result.Reason != "started-before" || sum() != 10 {
		t.Errorf("the same run again: started %d, %+v, counted %v", starts, result, sum())
	}
}

//go:build !windows

package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// setLimits writes what the owner chose.
func setLimits(t *testing.T, folder string, now limits) *spending {
	t.Helper()
	s := &spending{path: filepath.Join(folder, "spending.json"), now: time.Now}
	if err := s.create(); err != nil {
		t.Fatal(err)
	}
	if err := s.setLimits(now); err != nil {
		t.Fatal(err)
	}
	return s
}

// The public page promises this: 60 minutes and US$10 for a run and US$50 a day at first, and at most 240, 50 and 200.
func TestChoosingLimits(t *testing.T) {
	t.Parallel()
	w, _ := withRules(t)
	folder := w.runner.store.folder
	choose := func(change bool, answers ...string) (string, error) {
		return w.asks(func() error { return w.runner.Limits(t.Context(), change) }, answers...)
	}
	now := func() limits {
		t.Helper()
		got, err := (&spending{path: filepath.Join(folder, "spending.json"), now: time.Now}).limits()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	usual := limits{Minutes: 60, Cost: 10, Day: 50}
	if shown, err := choose(false); err != nil || !strings.Contains(shown, "60 minutes and US$10 for a run, US$50 a day") || !strings.Contains(shown, "rules --change") {
		t.Fatalf("%v %s", err, shown)
	}
	shown, err := choose(true, "90", "20", "100", "no")
	if err == nil || now() != usual {
		t.Fatalf("a no counts: %v, %+v", err, now())
	}
	for _, text := range []string{"At most 240", "At most 50", "At most 200", "90 minutes and US$20 for a run, US$100 a day"} {
		if !strings.Contains(shown, text) {
			t.Errorf("no %q before the yes in %s", text, shown)
		}
	}
	if _, err := choose(true, "90", "20", "100", "yes"); err != nil || now() != (limits{90, 20, 100}) {
		t.Fatalf("%v, %+v", err, now())
	}
	if _, err := choose(true, "", "5", "", "yes"); err != nil || now() != (limits{90, 5, 100}) { // Enter keeps
		t.Fatalf("%v, %+v", err, now())
	}
	// Too much, too little, and what isn't a whole number, each until it fits.
	if _, err := choose(true, "241", "0", "240", "51", "2.5", "50", "49", "201", "200", "yes"); err != nil || now() != (limits{240, 50, 200}) {
		t.Fatalf("%v, %+v", err, now())
	}
	if _, err := choose(true, "-1", "ten", "1e2"); err == nil || now() != (limits{240, 50, 200}) {
		t.Fatalf("%v, %+v", err, now())
	}
	// The rules of a project name the same numbers.
	if shown, err := w.rules(false); err != nil || !strings.Contains(shown, "240 minutes and US$50 for a run, US$200 a day") {
		t.Fatalf("%v %s", err, shown)
	}
	// Whoever connects again finds the same limits, as with what was counted.
	if err := w.runner.store.remove(); err != nil || now() != (limits{240, 50, 200}) {
		t.Errorf("%v, %+v", err, now())
	}
}

// Two starts at once may not pass the day's limit together, whatever the owner chose, and also while they
// change it.
func TestTwoRunsAtOnceWithTheOwnersLimits(t *testing.T) {
	t.Parallel()
	for range 50 {
		s := setLimits(t, t.TempDir(), limits{Minutes: 60, Cost: 30, Day: 100})
		if fits, err := s.reserve("before", 30); err != nil || !fits {
			t.Fatal(fits, err)
		}
		var wait sync.WaitGroup
		start := make(chan struct{})
		var fit [3]bool
		for i, run := range []string{"one", "two", "three"} { // there is place for two of them
			wait.Go(func() { <-start; fit[i], _ = s.reserve(run, 30) })
		}
		close(start)
		wait.Wait()
		all := 0
		for _, one := range fit {
			if one {
				all++
			}
		}
		if d, err := s.load(); err != nil || all != 2 || d.from("") != 90 {
			t.Fatalf("%v, %d fit, and it counts %v", err, all, d.from(""))
		}

		// The owner lowers the limit in another window, while another run starts.
		s = setLimits(t, t.TempDir(), limits{Minutes: 60, Cost: 30, Day: 100})
		lowered, fits := make(chan error, 1), make(chan bool, 1)
		go func() { lowered <- (&spending{path: s.path, now: time.Now}).setLimits(limits{60, 10, 20}) }()
		go func() { ok, _ := s.reserve("one", 30); fits <- ok }()
		if err := <-lowered; err != nil {
			t.Fatal(err)
		}
		<-fits
		if ok, err := s.reserve("two", 30); err != nil || ok {
			t.Fatalf("a run starts beyond the new limit: %v", err)
		}
	}
}

// The agent gets no more than what was counted for it, and the server can only ask for less.
func TestARunGetsTheOwnersLimits(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		chosen        limits
		asked         float64
		minutes       int
		cost, counted float64
	}{
		"less than the server asks for": {limits{20, 4, 50}, 10, 20, 4, 4},
		"more than the server asks for": {limits{120, 25, 50}, 10, 60, 10, 25}, // a server could name too little
		"the server asks for a lot":     {limits{120, 25, 50}, 1000, 60, 25, 25},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			folder := t.TempDir()
			s := setLimits(t, folder, test.chosen)
			q := &queue{run: oneRun, open: true, cost: test.asked}
			w, started := newWorker(t, q, folder)
			got := make(chan api.RunForRunner, 1)
			begin := w.begin
			w.begin = func(ctx context.Context, home string, run api.RunForRunner, log *journal) (agent, error) {
				got <- run
				return begin(ctx, home, run, log)
			}
			stop := working(t, w)
			defer stop()
			q.until(t, "the run starts", func() bool { return len(got) == 1 && len(started) == 1 })
			run, a := <-got, <-started
			if d, err := s.load(); err != nil || run.Minutes != test.minutes || run.Cost != test.cost || d.from("") != test.counted {
				t.Errorf("%v: %d minutes, US$%v, counted %v", err, run.Minutes, run.Cost, d.from(""))
			}
			q.until(t, "it says its limits", func() bool {
				return q.limits != nil && q.limits.Minutes == test.chosen.Minutes && q.limits.Cost == test.chosen.Cost
			})
			a.finish(tool.Finished)
		})
	}
}

// The owner chooses other limits in a second window while the computer is online. The server hears them before
// the next usual question, because the page names them before a start.
func TestNewLimitsAreToldAtOnce(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	q := &queue{}
	w, _ := newWorker(t, q, folder)
	w.pause = func() <-chan time.Time { return nil } // only the change can wake it
	w.chosen = w.spent.watch(t.Context(), time.Millisecond)
	stop := working(t, w)
	defer stop()
	says := func(minutes int) func() bool {
		return func() bool { return q.limits != nil && q.limits.Minutes == minutes }
	}
	q.until(t, "it says the usual limits", says(60))
	setLimits(t, folder, limits{Minutes: 30, Cost: 2, Day: 5})
	q.until(t, "it says the new ones", says(30))
}

// With limits that nobody can read, nothing starts. The computer names the file.
func TestUnreadableLimits(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "{", "{}", "null", `{"minutes":60,"cost":10,"day":5}`, `{"minutes":60,"cost":10,"day":5000}`, `{"minutes":-1,"cost":10,"day":50}`} {
		folder := t.TempDir()
		s := setLimits(t, folder, usualLimits)
		if err := os.WriteFile(s.limitsPath(), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		q := &queue{run: oneRun, open: true}
		w, started := newWorker(t, q, folder)
		if err := w.work(t.Context()); err == nil || !strings.Contains(err.Error(), s.limitsPath()) || len(q.claims) != 0 || len(started) != 0 {
			t.Errorf("%q: %v, asked %d times, started %d", text, err, len(q.claims), len(started))
		}
		if fits, err := s.reserve("one", 1); err == nil || fits {
			t.Errorf("%q: a run fits", text)
		}
	}
}

// After two questions, the agent gets only what the earlier parts haven't used. The owner lowers the limits during the
// second pause.
func TestTheOwnersLimitsCountForAllPartsOfARun(t *testing.T) {
	t.Parallel()
	for what, test := range map[string]struct {
		lowered limits
		used    int     // seconds before the third part, as the server says
		seconds int     // that the third part gets. 0 means that it doesn't start
		cost    float64 // the same
		over    string
	}{
		"nothing changed":            {limits{10, 10, 50}, 400, 200, 4, ""},
		"less time":                  {limits{7, 10, 50}, 400, 20, 4, ""},
		"no time left":               {limits{6, 10, 50}, 400, 0, 0, "time-limit"},
		"less money":                 {limits{10, 7, 50}, 400, 200, 1, ""},
		"no money left":              {limits{10, 5, 50}, 400, 0, 0, "cost-limit"},
		"the server says no seconds": {limits{7, 10, 50}, -1, 420, 4, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			folder := t.TempDir()
			s := setLimits(t, folder, limits{10, 10, 50})
			part := func(number, used int) api.RunForRunner {
				run := aStretch(number, "x")
				run.Minutes = 60
				if number > 1 && used >= 0 {
					left := 3600 - used
					run.Stretch.Seconds, run.Stretch.UsedSeconds = &left, &used
				}
				return run // it says that US$10 are left, also if that's wrong
			}
			q := &queue{next: []api.RunForRunner{part(1, 0), part(2, 100)}}
			w, started := newWorker(t, q, folder)
			got := make(chan api.RunForRunner, 9)
			begin := w.begin
			w.begin = func(ctx context.Context, home string, run api.RunForRunner, log *journal) (agent, error) {
				got <- run
				return begin(ctx, home, run, log)
			}
			stop := working(t, w)
			defer stop()
			for number, want := range []struct {
				seconds int
				cost    float64
			}{{600, 10}, {500, 7}} {
				run, a := <-got, <-started
				if timeOf(run) != time.Duration(want.seconds)*time.Second || run.Cost != want.cost {
					t.Errorf("part %d gets %s and US$%v", number+1, timeOf(run), run.Cost)
				}
				a.over <- tool.End{State: tool.Finished, How: tool.Reported, Cost: 3, Asked: &tool.Question{Text: "Which one?"}}
				a.once.Do(func() { close(a.events) })
				q.until(t, "it asks", func() bool { return len(q.pauses) == number+1 })
			}
			if err := s.setLimits(test.lowered); err != nil {
				t.Fatal(err)
			}
			q.mu.Lock()
			q.next = append(q.next, part(3, test.used))
			q.mu.Unlock()
			if test.over != "" {
				q.until(t, "it ends", func() bool { return len(q.ended) == 1 })
				if end := q.ended[0]; len(started) != 0 || end.State != api.RunResultStateStopped || end.Reason != test.over || end.Cost != 0 || !end.CostKnown || *end.Stretch != 3 {
					t.Errorf("%+v, and %d started", end, len(started))
				}
				if d, err := s.load(); err != nil || d.from("") != 6 {
					t.Errorf("the day counts %v, %v", d.from(""), err)
				}
				return
			}
			run, a := <-got, <-started
			if timeOf(run) != time.Duration(test.seconds)*time.Second || run.Cost != test.cost {
				t.Errorf("part 3 gets %s and US$%v", timeOf(run), run.Cost)
			}
			a.finish(tool.Finished)
		})
	}
}

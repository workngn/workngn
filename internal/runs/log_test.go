package runs

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTheLogOfARun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run, other := w.working(), w.computer(w.bo)
	line := func(number int, text string) LogLine {
		return LogLine{Number: number, HappenedAt: time.Now(), Kind: "said", Text: text}
	}
	read := func(after int64) (numbers []int, more bool) {
		t.Helper()
		lines, more, err := w.runs.Log(t.Context(), w.acme, w.ana, run.ID, after)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range lines {
			numbers = append(numbers, one.Number)
		}
		return numbers, more
	}
	for _, lines := range [][]LogLine{{line(1, "a"), line(2, "b")}, {line(2, "another b"), line(3, "c\x00\u202e\nd")}} {
		if err := w.runs.AddLog(t.Context(), w.laptop, run.ID, lines); err != nil {
			t.Fatal(err)
		}
	}
	if got, more := read(0); !slices.Equal(got, []int{1, 2, 3}) || more {
		t.Errorf("%v, %v", got, more)
	}
	if got, _ := read(2); !slices.Equal(got, []int{3}) {
		t.Errorf("%v", got)
	}
	if got := w.text("SELECT string_agg(text, '|' ORDER BY number) FROM run_log"); got != "a|b|c\nd" {
		t.Errorf("%q", got)
	}

	if err := w.runs.AddLog(t.Context(), other, run.ID, []LogLine{line(4, "x")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer: %v", err)
	}
	for what, bad := range map[string]LogLine{"number": line(0, "x"), "text": line(4, strings.Repeat("x", lineLimit+1)), "kind": {Number: 4, Kind: "x"}, "letters": line(4, "\xff")} {
		if err := w.runs.AddLog(t.Context(), w.laptop, run.ID, []LogLine{bad}); !errors.Is(err, ErrInvalidResult) {
			t.Errorf("a bad %s: %v", what, err)
		}
	}
	w.forbid(w.bo+" see", true)
	if _, _, err := w.runs.Log(t.Context(), w.acme, w.bo, run.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("Bo can't see the ticket: %v", err)
	}

	// Late lines arrive after the end, but only up to the limit.
	w.exec("UPDATE runs SET state = 'interrupted', ended_at = now(), log_size = $2 WHERE id = $1", run.ID, logLimit-100)
	if err := w.runs.AddLog(t.Context(), w.laptop, run.ID, []LogLine{line(4, "fits"), line(5, "doesn't fit")}); err != nil {
		t.Fatal(err)
	}
	if got, _ := read(3); !slices.Equal(got, []int{4}) {
		t.Errorf("%v", got)
	}
}

func TestRunSummaryOutlivesTheLog(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	line := LogLine{Number: 1, HappenedAt: time.Now(), Kind: "said", Text: "starting"}
	if err := w.runs.AddLog(t.Context(), w.laptop, run.ID, []LogLine{line}); err != nil {
		t.Fatal(err)
	}
	result := good
	result.Summary = &Summary{Said: "Fixed the login"}
	if _, err := w.runs.End(t.Context(), w.laptop, run.ID, result); err != nil {
		t.Fatal(err)
	}
	for _, age := range []struct {
		days  int
		lines string
	}{{89, "1"}, {90, "0"}} {
		w.exec("UPDATE runs SET ended_at = now() - make_interval(days => $2) WHERE id = $1", run.ID, age.days)
		if err := w.runs.CleanUp(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := w.text("SELECT count(*)::text FROM run_log WHERE run_id = $1", run.ID); got != age.lines {
			t.Errorf("after %d days: %s log lines, want %s", age.days, got, age.lines)
		}
		if summary := w.now(run).Summary; summary == nil || summary.Said != result.Summary.Said {
			t.Errorf("summary after %d days: %+v", age.days, summary)
		}
	}
}

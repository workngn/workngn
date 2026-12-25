package tool

import (
	"bufio"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/process"
)

func TestSomethingLeft(t *testing.T) {
	t.Parallel()
	r := &Working{Job: Job{Budget: 10}, Hide: NewHider("/home/ana"), good: true}
	end := r.judge(Seen{Ended: true, How: Reported}, process.End{Left: []process.Process{{PID: 7}}}, "")
	if end.State != Failed || end.Reason != LeftBehind {
		t.Errorf("end: %+v", end)
	}
}

// It can be the person's editor, so we name it, and don't say that we failed to end it.
func TestSomeoneHasTheCopyOpen(t *testing.T) {
	t.Parallel()
	r := &Working{Job: Job{Budget: 10}, Hide: NewHider("/home/ana"), good: true}
	editor, other := process.Process{PID: 7, Name: "Edi\u202etor", Holds: "/copy/x"}, process.Process{PID: 8, Name: "sh"}
	for want, left := range map[string][]process.Process{
		"Editor still has the run's files open. Close it, and the work can be saved.": {editor},
		"A program of this run couldn't be ended.":                                    {editor, other},
	} {
		if end := r.judge(Seen{Ended: true, How: Reported}, process.End{Left: left}, ""); end.State != Failed || end.Reason != LeftBehind || end.Detail != want {
			t.Errorf("end: %+v, want %q", end, want)
		}
	}
}

// The person's other programs used up the room. That only counts if the run failed.
func TestNoRoomForPrograms(t *testing.T) {
	t.Parallel()
	r := &Working{Job: Job{Budget: 10}, Hide: NewHider("/home/ana")}
	for name, s := range map[string]Seen{"no result": {}, "an error": {Ended: true, Result: "fork: Resource temporarily unavailable"}} {
		if end := r.judge(s, process.End{Code: 1, NoRoom: true}, ""); end.State != Failed || end.Reason != TooMany || !strings.Contains(end.Detail, "Close some") {
			t.Errorf("%s: %+v", name, end)
		}
	}
	r.good = true
	if end := r.judge(Seen{Ended: true, How: Reported}, process.End{NoRoom: true}, ""); end.State != Finished {
		t.Errorf("a good run: %+v", end)
	}
}

func TestHelperEndedItInTime(t *testing.T) {
	t.Parallel()
	r := &Working{Job: Job{Budget: 10}, Hide: NewHider("/home/ana")}
	if end := r.judge(Seen{}, process.End{Code: -1, TooLong: true}, ""); end.State != Stopped || end.Reason != TimeLimit {
		t.Errorf("end: %+v", end)
	}
}

func TestTooManyPrograms(t *testing.T) {
	t.Parallel()
	r := &Working{Job: Job{Budget: 10}, Hide: NewHider("/home/ana")}
	end := r.judge(Seen{}, process.End{Code: -1, Forced: true, TooMany: 401}, "")
	if end.State != Stopped || end.Reason != TooMany || !strings.Contains(end.Detail, "401") || end.Cost != 10 || end.Known() {
		t.Errorf("end: %+v", end)
	}
}

func TestTheLastCommands(t *testing.T) {
	t.Parallel()
	var did Did
	for _, text := range []string{"a", "b", "c", "d", "e", "b", "f"} {
		did.Count(text, text == "f")
	}
	if want := []Command{{"c", false}, {"d", false}, {"e", false}, {"b", false}, {"f", true}}; did.Ran != 7 || !slices.Equal(did.Commands, want) {
		t.Errorf("%+v", did)
	}
}

func TestReadLine(t *testing.T) {
	t.Parallel()
	lines := bufio.NewReaderSize(strings.NewReader("one\r\n"+strings.Repeat("x", 100)+"\n\n"+strings.Repeat("y", 50)+"\nend"), 16)
	for _, want := range []struct {
		line    string
		tooLong bool
	}{{"one", false}, {"", true}, {"", false}, {strings.Repeat("y", 50), false}, {"end", false}} {
		if line, tooLong, err := readLine(lines, 60); string(line) != want.line || tooLong != want.tooLong || err != nil {
			t.Errorf("got %q, %v, %v, want %+v", line, tooLong, err, want)
		}
	}
	if _, _, err := readLine(lines, 60); err != io.EOF {
		t.Errorf("at the end: %v", err)
	}
}

// While the computer sleeps, only the clock on the wall goes on.
func TestTheTimeCountsSleep(t *testing.T) {
	t.Parallel()
	now := time.Now()
	if got := passed(now, now.Add(-time.Minute), now.Round(0).Add(-2*time.Hour)); got != 2*time.Hour {
		t.Errorf("after a sleep: %s", got)
	}
	if got := passed(now, now.Add(-time.Hour), now.Round(0).Add(time.Hour)); got != time.Hour { // someone set the clock back
		t.Errorf("after a change of the clock: %s", got)
	}
}

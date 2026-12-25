//go:build darwin || linux

// Package tooltest has the tests that every coding tool must pass. A tool brings a pretend program that
// speaks its language, and plays the scenes below. What must come out is decided here, so no tool can leave
// something out. Nothing here can start a real tool.
package tooltest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/tool"
)

// Scene is something that the pretend tool plays.
type Scene string

const (
	// Good: it says something, reads and changes a file, runs a command that works, is refused something, and
	// then runs a command that fails. It ends well, and names what it cost: more than nothing, and less than US$5.
	Good Scene = "good"
	// Asks: it ends well, and the last line of its last message is Question.
	Asks Scene = "asks"
	// Repeats: it says Secret, and ends well.
	Repeats Scene = "repeats"
	// Garbage: broken lines, unknown messages and one of more than 16 MB. Then it ends well.
	Garbage Scene = "garbage"
	// Long: a command writes several megabytes. Then it ends well.
	Long Scene = "long"
	// NoCost: it ends well, but says nothing from which we could know the cost.
	NoCost Scene = "no-cost"
	// Leaves: it starts a program that goes on, says its number, and ends well.
	Leaves Scene = "leaves"

	// Fails: the tool itself says that it failed.
	Fails Scene = "fails"
	// NoResult: it works, and then the program ends without a word.
	NoResult Scene = "no-result"
	// NoSignIn and NoUsage: the AI company refuses, because of the sign-in or because of a limit.
	NoSignIn Scene = "no-sign-in"
	NoUsage  Scene = "no-usage"
	// Overspends: it reaches the budget of US$10.
	Overspends Scene = "overspends"

	// Works: it starts a program, says its own number and the one of that program, and works until it's asked
	// to stop. Stubborn is the same, but it doesn't listen.
	Works    Scene = "works"
	Stubborn Scene = "stubborn"

	// The next three load something else than we asked for: they work in another folder, without a sandbox,
	// or with a plugin. If nobody stops it, it writes the file Acted into the copy two seconds later.
	OtherFolder Scene = "other-folder"
	NoSandbox   Scene = "no-sandbox"
	Plugin      Scene = "plugin"

	// Hears: it waits for a text from Say, confirms it and repeats it. Only if the tool can take one.
	Hears Scene = "hears"

	// Looks: it only searches and reads in the copy, and ends well. LooksOutside gets the text of a file
	// outside, and Changes uses a tool that changes files. Both then write Acted, as above. Only if the tool can
	// only read.
	Looks        Scene = "looks"
	LooksOutside Scene = "looks-outside"
	Changes      Scene = "changes"
)

const (
	Word     = "question-abc123"
	Question = Word + ` {"question":"Which one?","choices":["Old","New"]}`
	Key      = "a-secret-key-of-ours"
	Secret   = "before " + Key + " \u202e\x1b[31mafter"
	Acted    = "acted"
)

// Pretend is a tool's pretend program.
type Pretend struct {
	Program string   // the test program itself
	Helper  []string // as in tool.Job
	// Task is what the job says, so that the program plays a scene.
	Task func(Scene) string
	// APIKey is a pretend key, for a tool that doesn't start without one.
	APIKey string
}

// All runs every test.
func All(t *testing.T, one tool.Tool, pretend Pretend) {
	s := set{one, pretend}
	for name, test := range map[string]func(*testing.T){
		"finishes": s.finishes, "asks": s.asks, "goes on": s.goesOn, "ends badly": s.endsBadly,
		"stops": s.stops, "time": s.time, "leaves nothing": s.leavesNothing, "only once": s.onlyOnce,
		"loaded something else": s.wrongStart, "texts": s.texts, "cost": s.cost, "can't": s.cannot, "limited": s.limited,
		"messages": s.messages, "only reads": s.onlyReads, "never the real one": s.neverTheRealOne,
		"skills": s.skills,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t)
		})
	}
}

type set struct {
	tool    tool.Tool
	pretend Pretend
}

const session = "3f0e7a52-6c1b-4f7e-9d61-0a4a5b0f1c2d"

func (s set) job(t *testing.T, scene Scene) tool.Job {
	t.Helper()
	all, err := os.MkdirTemp("", "tooltest-") // the name of a test has characters that agents can't work with
	if err == nil {
		t.Cleanup(func() { os.RemoveAll(all) })
		all, err = filepath.EvalSymlinks(all)
	}
	if err != nil {
		t.Fatal(err)
	}
	job := tool.Job{
		Program: s.pretend.Program, Helper: s.pretend.Helper, Run: filepath.Base(all), Session: session,
		Folder: filepath.Join(all, "ours"), Copy: filepath.Join(all, "copies", "one"), Temp: filepath.Join(all, "copies", "one-temp"),
		Closed:   []string{filepath.Join(all, "project"), filepath.Join(all, "copies")},
		Commands: []string{"go test *"}, Instructions: "Be careful.", Task: s.pretend.Task(scene), Word: Word,
		Time: 20 * time.Second, Budget: 10, Secrets: []string{Key},
	}
	if key := s.pretend.APIKey; key != "" {
		job.APIKey = func() string { return key }
	}
	if job.Task == "" {
		t.Fatalf("the pretend tool doesn't play %q", scene)
	}
	for _, path := range []string{job.Folder, job.Copy, job.Temp} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return job
}

func (s set) start(t *testing.T, job tool.Job) tool.Run {
	t.Helper()
	run, err := tool.Start(s.tool, job)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		run.Stop()
		for range run.Events() {
		}
		run.End()
	})
	return run
}

func (s set) play(t *testing.T, job tool.Job) ([]tool.Event, tool.End) {
	t.Helper()
	run := s.start(t, job)
	events := slices.Collect(each(run.Events()))
	return events, run.End()
}

func each(events <-chan tool.Event) func(func(tool.Event) bool) {
	return func(yield func(tool.Event) bool) {
		for e := range events {
			if !yield(e) {
				return
			}
		}
	}
}

func (s set) finishes(t *testing.T) {
	job := s.job(t, Good)
	events, end := s.play(t, job)
	if end.State != tool.Finished || end.Reason != "" || end.Message == "" || end.Version == "" || end.Model == "" || end.Session == "" || end.Asked != nil || len(end.Left) > 0 {
		t.Errorf("%+v", end)
	}
	if end.Did.Ran != 2 || len(end.Did.Commands) == 0 || !end.Did.Commands[len(end.Did.Commands)-1].Failed || end.Did.ChangedAfter {
		t.Errorf("%+v", end.Did)
	}
	for _, kind := range []tool.Kind{tool.Said, tool.Read, tool.Changed, tool.Ran, tool.Output, tool.Refused} {
		if !slices.ContainsFunc(events, func(e tool.Event) bool { return e.Kind == kind }) {
			t.Errorf("no event says %q: %+v", kind, events)
		}
	}
	for _, e := range events { // nobody sees where the copy is
		if strings.Contains(e.Text+e.File, job.Copy) {
			t.Errorf("%+v", e)
		}
	}
}

func (s set) asks(t *testing.T) {
	events, end := s.play(t, s.job(t, Asks))
	if end.State != tool.Finished || end.Asked == nil || end.Asked.Text != "Which one?" || !slices.Equal(end.Asked.Choices, []string{"Old", "New"}) {
		t.Fatalf("%+v", end)
	}
	if strings.Contains(end.Message, Word) || slices.ContainsFunc(events, func(e tool.Event) bool { return strings.Contains(e.Text, Word) }) {
		t.Errorf("people see our word: %+v %+v", end, events)
	}
	job := s.job(t, Asks)
	job.Word = ""
	if _, end := s.play(t, job); end.State != tool.Finished || end.Asked != nil {
		t.Errorf("it asked without being allowed to: %+v", end)
	}
}

func (s set) goesOn(t *testing.T) {
	job := s.job(t, Good)
	job.GoesOn, job.SessionOf = true, s.tool.Name()
	if _, end := s.play(t, job); end.State != tool.Finished || end.Session != job.Session {
		t.Errorf("%+v", end)
	}
	job = s.job(t, Good)
	job.GoesOn, job.SessionOf = true, "another"
	if _, err := tool.Start(s.tool, job); !errors.Is(err, tool.ErrOtherSession) {
		t.Errorf("it goes on with the session of another tool: %v", err)
	}
}

func (s set) endsBadly(t *testing.T) {
	for scene, want := range map[Scene]struct {
		state  tool.Ended
		reason tool.Reason
	}{
		Fails: {tool.Failed, tool.WithError}, NoResult: {tool.Failed, tool.NoResult}, NoSignIn: {tool.Failed, tool.SignedOut},
		NoUsage: {tool.Failed, tool.UsageLimit}, Overspends: {tool.Stopped, tool.CostLimit},
	} {
		t.Run(string(scene), func(t *testing.T) {
			t.Parallel()
			if _, end := s.play(t, s.job(t, scene)); end.State != want.state || end.Reason != want.reason {
				t.Errorf("%+v", end)
			}
		})
	}
}

func (s set) stops(t *testing.T) {
	for _, scene := range []Scene{Works, Stubborn} {
		t.Run(string(scene), func(t *testing.T) {
			t.Parallel()
			run := s.start(t, s.job(t, scene))
			running := programs(t, <-run.Events())
			run.Stop()
			run.Stop()
			for range run.Events() {
			}
			if end := run.End(); end.State != tool.Stopped || end.Reason != tool.ByPerson {
				t.Errorf("%+v", end)
			}
			gone(t, running)
		})
	}
	run := s.start(t, s.job(t, Good))
	for range run.Events() {
	}
	run.Stop()
	if end := run.End(); end.State != tool.Finished {
		t.Errorf("a stop after the end changed it: %+v", end)
	}
}

func (s set) time(t *testing.T) {
	job := s.job(t, Works)
	job.Time = 4 * time.Second // enough to start and say something, also on a busy computer
	events, end := s.play(t, job)
	if end.State != tool.Stopped || end.Reason != tool.TimeLimit || len(events) == 0 {
		t.Fatalf("%+v %+v", end, events)
	}
	gone(t, programs(t, events[0]))
}

func (s set) leavesNothing(t *testing.T) {
	events, end := s.play(t, s.job(t, Leaves))
	if end.State != tool.Finished || len(end.Left) > 0 || len(events) == 0 {
		t.Fatalf("%+v %+v", end, events)
	}
	gone(t, programs(t, events[0]))
}

func (s set) onlyOnce(t *testing.T) {
	job := s.job(t, Good)
	s.play(t, job)
	if _, err := tool.Start(s.tool, job); err == nil || !tool.PerhapsStarted(err) {
		t.Errorf("the same job started twice: %v", err)
	}
}

// wrongStart ends a run before the agent does anything.
func (s set) wrongStart(t *testing.T) {
	for _, scene := range []Scene{OtherFolder, NoSandbox, Plugin} {
		t.Run(string(scene), func(t *testing.T) {
			t.Parallel()
			s.endsAtOnce(t, s.job(t, scene))
		})
	}
}

func (s set) endsAtOnce(t *testing.T, job tool.Job) {
	t.Helper()
	if _, end := s.play(t, job); end.State != tool.Failed || end.Reason != tool.WrongStart {
		t.Errorf("%+v", end)
	}
	if _, err := os.Stat(filepath.Join(job.Copy, Acted)); err == nil {
		t.Error("the agent went on")
	}
}

func (s set) texts(t *testing.T) {
	for _, scene := range []Scene{Repeats, Garbage, Long} {
		t.Run(string(scene), func(t *testing.T) {
			t.Parallel()
			job := s.job(t, scene)
			job.Time = time.Minute // a busy computer needs more than 20 seconds with the race detector
			events, end := s.play(t, job)
			if end.State != tool.Finished {
				t.Errorf("%+v", end)
			}
			all := end.Message + end.Detail
			for _, e := range events {
				if all += e.Text + e.File; len(e.Text) > 32<<10 {
					t.Errorf("an event of %d bytes", len(e.Text))
				}
			}
			for _, never := range []string{Key, "\u202e", "\x1b"} {
				if strings.Contains(all, never) {
					t.Errorf("people see %q", never)
				}
			}
			if scene == Repeats && !strings.Contains(all, "before") {
				t.Error("the rest of the text is missing")
			}
		})
	}
}

// cost checks that a run never counts as free or cheap only because nobody knows better.
func (s set) cost(t *testing.T) {
	job := s.job(t, Good)
	_, end := s.play(t, job)
	if known := s.tool.Can().Cost; end.How != known || known != tool.Unknown && !(end.Cost > 0 && end.Cost < 5) {
		t.Errorf("%+v", end)
	}
	job = s.job(t, NoCost)
	if _, end := s.play(t, job); end.How != tool.Unknown || end.Cost != job.Budget {
		t.Errorf("%+v", end)
	}
}

// cannot tries what the tool doesn't support. Nothing may start.
func (s set) cannot(t *testing.T) {
	can := s.tool.Can()
	once, reads, workspace := s.job(t, Good), s.job(t, Good), s.job(t, Good)
	workspace.Workspace = &tool.Server{Name: "ours", Command: []string{"/our/program"}, Tools: []string{"look"}}
	once.Once, once.Commands = "go test ./...", nil
	reads.OnlyReads, reads.Commands, reads.Word = true, nil, ""
	for _, try := range []struct {
		can bool
		job tool.Job
	}{{can.OneCommand, once}, {can.OnlyReads, reads}, {can.Workspace, workspace}} {
		if try.can {
			continue
		}
		if _, err := tool.Start(s.tool, try.job); !errors.Is(err, tool.ErrCannot) {
			t.Errorf("%v", err)
		}
	}
}

// limited: who only reads, or runs one permitted command, never gets our tools for the workspace.
func (s set) limited(t *testing.T) {
	once, reads := s.job(t, Good), s.job(t, Good)
	once.Once, once.Commands = "go test ./...", nil
	reads.OnlyReads, reads.Commands, reads.Word = true, nil, ""
	for _, job := range []tool.Job{once, reads} {
		job.Workspace = &tool.Server{Name: "ours", Command: []string{"/our/program"}, Tools: []string{"look"}}
		if _, err := tool.Start(s.tool, job); err == nil {
			t.Error("it started")
		}
	}
}

func (s set) messages(t *testing.T) {
	if !s.tool.Can().Messages {
		run := s.start(t, s.job(t, Works))
		<-run.Events()
		if err := run.Say("1", "Use the old name."); !errors.Is(err, tool.ErrCannot) {
			t.Errorf("%v", err)
		}
		return
	}
	run := s.start(t, s.job(t, Hears))
	if err := run.Say("1", "Use the old name."); err != nil {
		t.Fatal(err)
	}
	events := slices.Collect(each(run.Events()))
	if !slices.Contains(events, tool.Event{Kind: tool.Heard, Text: "1"}) || !slices.ContainsFunc(events, func(e tool.Event) bool { return e.Kind == tool.Said && strings.Contains(e.Text, "Use the old name.") }) {
		t.Errorf("%+v", events)
	}
	if err := run.Say("2", "Too late."); !errors.Is(err, tool.ErrOver) {
		t.Errorf("%v", err)
	}
}

func (s set) onlyReads(t *testing.T) {
	if !s.tool.Can().OnlyReads {
		t.Skip("this tool can't only read, see the test can't")
	}
	job := func(scene Scene) tool.Job {
		job := s.job(t, scene)
		job.OnlyReads, job.Commands, job.Word = true, nil, ""
		return job
	}
	events, end := s.play(t, job(Looks))
	if end.State != tool.Finished || end.Message == "" || !slices.ContainsFunc(events, func(e tool.Event) bool { return e.Kind == tool.Read }) {
		t.Errorf("%+v %+v", end, events)
	}
	s.endsAtOnce(t, job(LooksOutside))
	s.endsAtOnce(t, job(Changes))
}

// skills is about the folder beside the copy. The runner makes it, and the agent can only read it. A tool that
// doesn't support it must say so, because an agent never works without its skills silently.
func (s set) skills(t *testing.T) {
	job := s.job(t, Good)
	folder := job.Copy + "-skills"
	file := filepath.Join(folder, "tests", "SKILL.md")
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte("Run them"), 0o600)); err != nil {
		t.Fatal(err)
	}
	other := job.Copy + "-link" // beside the copy, so that only the check for links can refuse it
	if err := os.Symlink(folder, other); err != nil {
		t.Fatal(err)
	}
	for name, wrong := range map[string]string{"a link": other, "missing": folder + "-2", "the copy": job.Copy, "all copies": filepath.Dir(job.Copy), "our own folder": job.Folder} {
		no := job
		no.Skills = wrong
		if run, err := tool.Start(s.tool, no); err == nil {
			run.Stop()
			t.Errorf("it started with the wrong skills: %s", name)
		}
	}
	job.Skills = folder
	run, err := tool.Start(s.tool, job)
	if errors.Is(err, tool.ErrCannot) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for range run.Events() {
	}
	if end := run.End(); end.State != tool.Finished {
		t.Errorf("%+v", end)
	}
	if text, err := os.ReadFile(file); err != nil || string(text) != "Run them" {
		t.Errorf("the skill is different now: %q, %v", text, err)
	}
}

func (s set) neverTheRealOne(t *testing.T) {
	job := s.job(t, Good)
	job.Program = "/bin/echo"
	if _, err := tool.Start(s.tool, job); !errors.Is(err, tool.ErrNotTheRealOne) {
		t.Errorf("%v", err)
	}
}

// programs reads the numbers that the pretend tool says.
func programs(t *testing.T, e tool.Event) (all []int) {
	t.Helper()
	for field := range strings.FieldsSeq(e.Text) {
		var pid int
		if _, err := fmt.Sscan(field, &pid); err != nil || pid < 2 {
			t.Fatalf("no number in %+v", e)
		}
		all = append(all, pid)
	}
	if len(all) == 0 {
		t.Fatalf("no number in %+v", e)
	}
	return all
}

func gone(t *testing.T, all []int) {
	t.Helper()
	for _, pid := range all {
		// An ended program keeps its number for a moment, until the system takes note.
		for deadline := time.Now().Add(3 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("process %d still runs", pid)
				break
			}
		}
	}
}

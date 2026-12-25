package runs

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/accounts"
)

// finished is a run that has ended and whose computer now sends what it changed.
func (w *world) finished() Run {
	w.t.Helper()
	run := w.working()
	w.end(run, Result{State: Finished, Branch: "agent/APP-1-1", Commit: "abc", Work: &Work{Folder: "APP-1-1", Saved: true, Files: 2}})
	return run
}

func onePiece() Piece {
	return Piece{Branch: "agent/APP-1-1", Commit: "abc", Work: Work{Folder: "APP-1-1", Saved: true, Files: 2}, Shown: true, Last: true, Files: []Change{
		{ChangedFile: ChangedFile{Number: 1, Name: "a\u202e.go", Kind: "changed", Added: 1, Removed: 1, Hidden: 7}, Parts: []Place{{1, 1, []string{" x", "-old", "+new\u202e", noBreak}, []int{1}}}},
		{ChangedFile: ChangedFile{Number: 2, Name: ".env", Kind: "added", Added: 3, Missing: "secret"}},
	}}
}

func (w *world) state(personID string, run Run) string {
	w.t.Helper()
	all, err := w.runs.Changes(w.t.Context(), w.acme, personID, run.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return all.State
}

func (w *world) rows(run Run) string {
	return w.text("SELECT count(*)::text FROM run_changes WHERE run_id = $1", run.ID)
}

func TestReadingWhatARunChanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.working()
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); !errors.Is(err, ErrInvalidResult) {
		t.Errorf("while it works: %v", err)
	}
	if state := w.state(w.ana, run); state != "nothing" {
		t.Errorf("while it works: %s", state)
	}
	w.end(run, Result{State: Finished, Branch: "agent/APP-1-1", Commit: "abc", Work: &Work{Folder: "APP-1-1", Saved: true, Files: 2}})
	if state := w.state(w.ana, run); state != "coming" {
		t.Errorf("before they arrive: %s", state)
	}
	first, second := onePiece(), onePiece()
	first.Last, first.Files, second.Files = false, first.Files[:1], second.Files[1:]
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, first); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Change(t.Context(), w.acme, w.ana, run.ID, 1); !errors.Is(err, ErrNotFound) || w.state(w.ana, run) != "coming" {
		t.Errorf("half of them can be read: %v", err)
	}
	for _, piece := range []Piece{second, first, second} { // an answer got lost, so it begins again
		if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, piece); err != nil {
			t.Fatal(err)
		}
	}
	all, err := w.runs.Changes(t.Context(), w.acme, w.ana, run.ID)
	// The server counts the hidden places itself, and writes out what nobody could see.
	if err != nil || all.State != "here" || len(all.Files) != 2 || all.Files[0].Name != "a[U+202E].go" || all.Files[0].Hidden != 1 || all.Files[1].Missing != "secret" {
		t.Fatalf("%+v, %v", all, err)
	}
	one, err := w.runs.Change(t.Context(), w.acme, w.ana, run.ID, 1)
	if err != nil || len(one.Parts) != 1 || !slices.Equal(one.Parts[0].Lines, []string{" x", "-old", "+new[U+202E]", noBreak}) || !slices.Equal(one.Parts[0].Hidden, []int{1}) {
		t.Errorf("%+v, %v", one, err)
	}

	// Whoever can't see the ticket finds nothing, and the computer of someone else can't write.
	w.forbid(w.ana+" see", true)
	_, err1 := w.runs.Changes(t.Context(), w.acme, w.ana, run.ID)
	_, err2 := w.runs.Change(t.Context(), w.acme, w.ana, run.ID, 1)
	err3 := w.runs.DeleteChanges(t.Context(), w.acme, w.ana, run.ID)
	err4 := w.runs.AddChanges(t.Context(), w.computer(w.ana), run.ID, onePiece())
	for i, err := range []error{err1, err2, err3, err4} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%d: %v", i+1, err)
		}
	}
	w.forbid(w.ana+" see", false)

	w.exec("UPDATE runs SET ended_at = now() - interval '91 days' WHERE id = $1", run.ID)
	if _, err := w.runs.Change(t.Context(), w.acme, w.ana, run.ID, 1); !errors.Is(err, ErrNotFound) || w.state(w.ana, run) != "deleted" {
		t.Errorf("after 90 days: %v", err)
	}
	if err := w.runs.CleanUp(t.Context()); err != nil || w.rows(run) != "0" {
		t.Errorf("they stay in the database: %v", err)
	}
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); err != nil || w.rows(run) != "0" {
		t.Errorf("they come back: %v", err)
	}
}

// People can read them while the agent waits for an answer. When it has gone on, the old ones don't count.
func TestChangesOfAPausedRun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.paused()
	send := func(want string) {
		t.Helper()
		if state := w.state(w.ana, run); state != "coming" {
			t.Errorf("before they arrive: %s", state)
		}
		if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); err != nil {
			t.Fatal(err)
		}
		if state := w.state(w.ana, run); state != want {
			t.Errorf("%s, not %s", state, want)
		}
		if one, err := w.runs.Change(t.Context(), w.acme, w.ana, run.ID, 1); err != nil || len(one.Parts) != 1 {
			t.Errorf("one file: %+v, %v", one, err)
		}
	}
	again := func(number int) {
		t.Helper()
		if err := w.answer(w.ana, run, number-1, "Old"); err != nil {
			t.Fatal(err)
		}
		if now, err := w.runs.Take(t.Context(), w.laptop, w.goesOn()); err != nil || now == nil || now.Stretch != number {
			t.Fatalf("%+v, %v", now, err)
		}
		if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); !errors.Is(err, ErrInvalidResult) {
			t.Errorf("while it works: %v", err)
		}
		if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(number, 1), which); err != nil {
			t.Fatal(err)
		}
	}
	send("here")
	again(2)
	send("here")
	// Somebody deletes them, for example because of a key. The next start has the same key, so they stay away.
	if err := w.runs.DeleteChanges(t.Context(), w.acme, w.ana, run.ID); err != nil || w.state(w.ana, run) != "deleted" || w.rows(run) != "0" {
		t.Fatalf("they are still there: %v", err)
	}
	again(3)
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); err != nil || w.state(w.ana, run) != "deleted" || w.rows(run) != "0" {
		t.Errorf("deleted ones came back: %v", err)
	}
}

func TestChangesWithoutAYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.finished()
	no := onePiece()
	no.Shown = false
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, no); !errors.Is(err, ErrInvalidResult) || w.rows(run) != "0" {
		t.Errorf("lines without a yes: %v", err)
	}
	// The yes ended while the lines were on their way. What is here already must go.
	half := onePiece()
	half.Last = false
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, half); err != nil || w.rows(run) != "2" {
		t.Fatal(err)
	}
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, Piece{Branch: half.Branch, Commit: half.Commit, Work: half.Work, Last: true}); err != nil || w.rows(run) != "0" || w.state(w.ana, run) != "off" {
		t.Errorf("the earlier piece stays: %v", err)
	}
	for i := range no.Files {
		no.Files[i].Parts, no.Files[i].Missing = nil, "off"
	}
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, no); err != nil || w.state(w.ana, run) != "off" {
		t.Errorf("%v", err)
	}
	for what, spoil := range map[string]func(*Piece){
		"a line without a sign":    func(p *Piece) { p.Files[0].Parts[0].Lines[0] = "x" },
		"another note":             func(p *Piece) { p.Files[0].Parts[0].Lines[3] = `\ x` },
		"a hidden line too far":    func(p *Piece) { p.Files[0].Parts[0].Hidden = []int{4} },
		"another reason":           func(p *Piece) { p.Files[1].Missing = "x" },
		"a file number that is 0":  func(p *Piece) { p.Files[1].Number = 0 },
		"too many lines in a file": func(p *Piece) { p.Files[0].Parts[0].Lines[2] = "+" + strings.Repeat("x", mostOfFile) },
	} {
		piece := onePiece()
		spoil(&piece)
		if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, piece); !errors.Is(err, ErrInvalidResult) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// The computer forgot the agent's secrets before it sent the list. The page stops waiting for it.
func TestChangesThatNeverCome(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.working()
	w.end(run, Result{State: Finished, Branch: "agent/APP-1-1", Commit: "abc", Work: &Work{Folder: "APP-1-1", Saved: true, Files: 2}})
	lost := onePiece()
	lost.Lost, lost.Shown = true, false
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, lost); !errors.Is(err, ErrInvalidResult) || w.state(w.ana, run) != "coming" {
		t.Errorf("with files: %v", err)
	}
	lost.Files, lost.More = nil, 0
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, lost); err != nil || w.state(w.ana, run) != "lost" {
		t.Errorf("%v, %s", err, w.state(w.ana, run))
	}
	if now := w.now(run); now.Branch != "agent/APP-1-1" || now.Commit != "abc" || now.Work.Files != 2 {
		t.Errorf("%+v", now)
	}
}

// A run without a saved copy says what is true: the computer tries again, or it never will.
func TestWhyNobodyCanGoOnFromUnsavedWork(t *testing.T) {
	t.Parallel()
	for lost, want := range map[bool]string{false: "tries that again when it starts", true: "can't get onto a branch any more"} {
		w := newWorld(t)
		w.approve(w.laptop)
		run := w.working()
		w.end(run, Result{State: Interrupted, Work: &Work{Folder: "APP-1-1", SecretsLost: lost}})
		err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
			return w.runs.MayContinue(t.Context(), tx, w.acme, run.TicketID, run.AgentID, run.ID)
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", lost, err)
		}
	}
}

// The copy could only be saved when the runner started again.
func TestWorkThatIsSavedLater(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.working()
	w.end(run, Result{State: Interrupted, Work: &Work{Folder: "APP-1-1"}})
	if state := w.state(w.ana, run); state != "unsaved" {
		t.Error(state)
	}
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); err != nil {
		t.Fatal(err)
	}
	if now := w.now(run); now.Work == nil || !now.Work.Saved || now.Branch != "agent/APP-1-1" || now.Commit != "abc" || w.state(w.ana, run) != "here" {
		t.Errorf("%+v", now)
	}
	// Afterwards, nothing changes the branch any more.
	other := onePiece()
	other.Branch, other.Commit = "main", "def"
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, other); err != nil || w.now(run).Commit != "abc" {
		t.Errorf("%v", err)
	}
}

func TestDeletingWhatARunChanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.finished()
	cy, _, err := accounts.New(w.pool, true).SignUp(t.Context(), "Cy", "cy@example.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	w.exec("INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, cy.ID)
	if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); err != nil {
		t.Fatal(err)
	}
	if err := w.runs.DeleteChanges(t.Context(), w.acme, cy.ID, run.ID); !errors.Is(err, ErrNotYours) || w.rows(run) != "2" {
		t.Errorf("Cy: %v", err)
	}
	for person, may := range map[string]bool{w.ana: true, w.bo: true, cy.ID: false} { // Ana owns the workspace, and Bo the computer
		if all, err := w.runs.Changes(t.Context(), w.acme, person, run.ID); err != nil || all.MayDelete != may {
			t.Errorf("%+v, %v", all, err)
		}
	}
	// The computer sends again and again while Bo deletes. Nothing may come back.
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			for range 20 {
				if err := w.runs.AddChanges(t.Context(), w.laptop, run.ID, onePiece()); err != nil {
					t.Error(err)
				}
			}
		})
	}
	if err := w.runs.DeleteChanges(t.Context(), w.acme, w.bo, run.ID); err != nil {
		t.Error(err)
	}
	if w.rows(run) != "0" {
		t.Error("they are still there")
	}
	all.Wait()
	if w.rows(run) != "0" || w.state(w.ana, run) != "deleted" {
		t.Error("they came back")
	}
}

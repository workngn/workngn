package runs

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"workbench/internal/skills"
)

func (w *world) skill(name string) string {
	w.t.Helper()
	made, err := skills.New(w.pool, w.log).Create(w.t.Context(), w.acme, w.ana, skills.Details{ID: newID(), Name: name, Content: skills.Content{Description: "For " + name, Instructions: "One"}})
	if err != nil {
		w.t.Fatal(err)
	}
	return made.ID
}

func (w *world) give(skillID string, number int) {
	w.t.Helper()
	if _, err := skills.New(w.pool, w.log).Give(w.t.Context(), w.acme, w.bo, w.claude, skillID, number); err != nil {
		w.t.Fatal(err)
	}
}

func names(list []Skill) (all []string) {
	for _, one := range list {
		name := fmt.Sprintf("%s %d", one.Name, one.Number)
		if one.TakenAway {
			name += " taken away"
		}
		all = append(all, name)
	}
	return all
}

// The yes to a run is also a yes to the versions of the skills that the question named.
func TestARunKeepsTheSkillsOfItsYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	all := skills.New(w.pool, w.log)
	tests, words := w.skill("tests"), w.skill("words")
	w.give(tests, 1)
	w.give(words, 1)
	ticket := w.ticket(w.app)
	offered, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticket, w.claude, "", nil)
	if err != nil || !slices.Equal(names(offered.Gets.Skills), []string{"tests 1", "words 1"}) || offered.Gets.Skills[0].Description != "For tests" {
		t.Fatalf("%+v, %v", offered.Gets.Skills, err)
	}

	// An edit alone changes nothing. The owner's yes to it needs a new question.
	if _, err := all.Edit(t.Context(), w.acme, w.ana, tests, 1, skills.Content{Description: "For tests", Instructions: "Two"}, ""); err != nil {
		t.Fatal(err)
	}
	if *w.yes(ticket, w.claude, w.ana) != offered.Yes {
		t.Error("an edit that nobody accepted needs another yes")
	}
	w.give(tests, 2)
	if *w.yes(ticket, w.claude, w.ana) == offered.Yes {
		t.Error("the yes is the same for another version")
	}
	run, err := w.start(ticket, w.claude, w.ana)
	if err != nil {
		t.Fatal(err)
	}

	// While it waits, the owner goes back to version 1 and takes the other skill away.
	w.give(tests, 1)
	if _, err := all.Take(t.Context(), w.acme, w.bo, w.claude, words); err != nil {
		t.Fatal(err)
	}
	fetch := func(run Run, skillID string) (int, error) {
		return w.runs.FetchSkill(t.Context(), w.laptop, run.ID, skillID)
	}
	if _, err := fetch(run, tests); !errors.Is(err, ErrNotFound) {
		t.Errorf("before the computer took the run: %v", err)
	}
	taken, err := w.runs.Take(t.Context(), w.laptop, w.taking())
	if err != nil || taken == nil {
		t.Fatal(taken, err)
	}
	for range 2 { // the second time after a lost answer
		if number, err := fetch(run, tests); err != nil || number != 2 {
			t.Errorf("%d, %v", number, err)
		}
	}
	if number, err := fetch(run, words); err != nil || number != 0 {
		t.Errorf("a skill that was taken away: %d, %v", number, err)
	}
	if sent, err := w.runs.Sent(t.Context(), w.acme, w.ana, run.ID); err != nil || !slices.Equal(names(sent.Skills), []string{"tests 2", "words 1 taken away"}) {
		t.Errorf("%q, %v", names(sent.Skills), err)
	}

	// Nobody else gets one, and nothing that the yes wasn't about.
	other := w.skill("other")
	w.give(other, 1)
	if _, err := fetch(run, other); !errors.Is(err, ErrNotFound) {
		t.Errorf("a skill from after the yes: %v", err)
	}
	if _, err := w.runs.FetchSkill(t.Context(), w.computer(w.bo), run.ID, tests); !errors.Is(err, ErrNotFound) {
		t.Errorf("another computer: %v", err)
	}
	if _, err := fetch(Run{ID: "x"}, tests); !errors.Is(err, ErrNotFound) {
		t.Errorf("no run: %v", err)
	}
	if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fetch(run, tests); !errors.Is(err, ErrNotFound) {
		t.Errorf("after someone stopped it: %v", err)
	}
}

package tickets_test

import (
	"fmt"
	"slices"
	"testing"

	"workbench/internal/dbtest"
	"workbench/internal/tickets"
)

// Titles are in meanwhile_test.go.
func TestConcurrentDescription(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	names := [2]string{"ana", "bo"}
	texts := [2]string{"First", "Second"}
	original := s.create(t, s.ana, "Old")
	var saved [2]tickets.Ticket
	answers := dbtest.Together(t, s.pool, func(i int) error {
		var err error
		saved[i], err = s.Change(t.Context(), s.acme, original.ID, []string{s.ana, s.bo}[i], tickets.Changes{Description: &texts[i], DescriptionVersion: original.DescriptionVersion})
		return err
	})
	i := dbtest.Winner(t, answers, tickets.ErrDescriptionChanged)
	got, err := s.Get(t.Context(), s.acme, original.ID, s.bo)
	if err != nil || got != saved[i] || got.Description != texts[i] || got.Version != 2 {
		t.Errorf("saved %+v, read %+v, %v", saved[i], got, err)
	}
	if history := s.history(t, original.ID); !slices.Equal(history, []string{"1 " + names[i] + " description >"}) {
		t.Errorf("history: %v", history)
	}
}

func TestConcurrentChoices(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	people := [2]string{s.ana, s.bo}
	names := [2]string{"ana", "bo"}
	status := [2]tickets.Status{tickets.InReview, tickets.Backlog}
	priority := [2]tickets.Priority{tickets.High, tickets.Low}
	labels := [2]string{s.label(t, "Bug"), s.label(t, "Slow")}
	id := s.create(t, s.ana, "Old").ID
	var saved [2]tickets.Ticket
	answers := dbtest.Together(t, s.pool, func(i int) error {
		var err error
		saved[i], err = s.Change(t.Context(), s.acme, id, people[i], tickets.Changes{Status: &status[i], Priority: &priority[i], AssigneeID: &people[i], AddLabels: []string{labels[i]}})
		return err
	})
	if answers != [2]error{} {
		t.Fatal(answers)
	}
	first := 0
	if saved[1].Version == 2 {
		first = 1
	}
	last := 1 - first
	for i, one := range saved {
		if one.Status != status[i] || one.Priority != priority[i] || one.AssigneeID != people[i] {
			t.Errorf("reply %d: %+v", i, one)
		}
	}
	got, err := s.Get(t.Context(), s.acme, id, people[first])
	if err != nil || got != saved[last] || got.Version != 3 || saved[first].Version != 2 || saved[first].LabelIDs != labels[first] ||
		(got.LabelIDs != labels[0]+","+labels[1] && got.LabelIDs != labels[1]+","+labels[0]) {
		t.Errorf("replies %+v, stored %+v, %v", saved, got, err)
	}
	var want []string
	old := [3]string{"todo", "none", ""}
	for _, i := range []int{first, last} {
		values := [3]string{string(status[i]), string(priority[i]), names[i]}
		for j, field := range []string{"status", "priority", "assignee"} {
			want = append(want, fmt.Sprintf("%d %s %s %s>%s", len(want)+1, names[i], field, old[j], values[j]))
		}
		want = append(want, fmt.Sprintf("%d %s labels >%s", len(want)+1, names[i], []string{"Bug", "Slow"}[i]))
		old = values
	}
	if history := s.history(t, id); !slices.Equal(history, want) {
		t.Errorf("history: %v, want %v", history, want)
	}
}

func TestConcurrentLink(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	a, b := s.create(t, s.ana, "a"), s.create(t, s.bo, "b")
	answers := dbtest.Together(t, s.pool, func(i int) error {
		result, err := s.AddLink(t.Context(), s.acme, a.ID, []string{s.ana, s.bo}[i], tickets.Blocks, b.ID)
		if err == nil && (len(result.List) != 1 || result.List[0].Ticket.ID != b.ID || result.List[0].Kind != tickets.Blocks) {
			t.Errorf("reply %d: %+v", i, result)
		}
		return err
	})
	if answers != [2]error{} || s.links(t, s.ana, a.ID) != "blocks b" || s.links(t, s.bo, b.ID) != "blocked_by a" {
		t.Fatalf("link: %v", answers)
	}
	left, right := s.history(t, a.ID), s.history(t, b.ID)
	if len(left) != 1 || len(right) != 1 {
		t.Fatalf("history: %v %v", left, right)
	}
	for _, name := range []string{"ana", "bo"} {
		if left[0] == "1 "+name+" blocks >WEB-2" && right[0] == "1 "+name+" blocked_by >WEB-1" {
			return
		}
	}
	t.Errorf("history: %v %v", left, right)
}

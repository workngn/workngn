package projects_test

import (
	"testing"

	"workbench/internal/dbtest"
	"workbench/internal/projects"
)

func TestConcurrentLabel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	project := s.create(t, "Web", "WEB")
	label, err := s.CreateLabel(t.Context(), s.acme, project.ID, s.ana, newID(), "Bug", "gray")
	if err != nil {
		t.Fatal(err)
	}
	name, color := "Slow", "blue"
	changes := [2]projects.LabelChanges{{Name: &name}, {Color: &color}}
	before := dbtest.Changes(t, s.pool, "projects_changed", s.app)
	var saved [2]projects.Label
	answers := dbtest.Together(t, s.pool, func(i int) error {
		var err error
		saved[i], err = s.ChangeLabel(t.Context(), s.acme, project.ID, []string{s.ana, s.bo}[i], label.ID, changes[i])
		return err
	})
	want := projects.Label{ID: label.ID, Name: name, Color: color}
	renamed, recolored := label, label
	renamed.Name, recolored.Color = name, color
	if answers != [2]error{} {
		t.Fatal(answers)
	}
	if saved != [2]projects.Label{renamed, want} && saved != [2]projects.Label{want, recolored} {
		t.Errorf("replies %+v", saved)
	}
	got, err := s.Labels(t.Context(), s.acme, project.ID, s.bo)
	if err != nil || len(got) != 1 || got[0] != want {
		t.Errorf("stored %+v, %v", got, err)
	}
	if n := dbtest.Changes(t, s.pool, "projects_changed", s.app) - before; n != 2 {
		t.Errorf("%d label updates", n)
	}
}

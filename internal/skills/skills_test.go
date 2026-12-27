package skills_test

import (
	"crypto/rand"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/skills"
	"workbench/internal/workspaces"
)

func TestASkillsLife(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first := skills.Content{Description: " When you change the database. ", Instructions: "Write a migration.\r\nTest it.\n", Files: []skills.File{
		{Path: "scripts/check.sh", Text: "#!/bin/sh\r\necho ok\r\n"}, {Path: "Notes.md", Text: ""},
	}}
	made := w.create(t, w.bo, "database-changes", first)
	if made.Name != "database-changes" || made.Version != 1 || made.Description != "When you change the database." || made.AuthorName != "Bo" || made.Archived {
		t.Errorf("%+v", made)
	}
	saved := skills.Content{Description: "When you change the database.", Instructions: "Write a migration.\nTest it.", Files: []skills.File{
		{Path: "Notes.md", Text: ""}, {Path: "scripts/check.sh", Text: "#!/bin/sh\r\necho ok\r\n"},
	}}
	w.expect(t, made.ID, 1, saved)

	// Somebody else edits it. The first version stays as it was.
	second := saved
	second.Instructions, second.Files = "Ask first.", saved.Files[:1]
	now, err := w.skills.Edit(t.Context(), w.acme, w.ana, made.ID, 1, second, "")
	if err != nil || now.Version != 2 || now.AuthorName != "Ana" {
		t.Fatalf("%+v %v", now, err)
	}
	w.expect(t, made.ID, 1, saved)
	w.expect(t, made.ID, 2, second)

	// The same edit once more, because the answer got lost, adds nothing.
	if now, err = w.skills.Edit(t.Context(), w.acme, w.ana, made.ID, 1, second, ""); err != nil || now.Version != 2 {
		t.Errorf("%+v %v", now, err)
	}
	// Bo still sees version 1. His edit would silently undo Ana's.
	third := saved
	third.Instructions = "Something else."
	if _, err = w.skills.Edit(t.Context(), w.acme, w.bo, made.ID, 1, third, ""); !errors.Is(err, skills.ErrChangedMeanwhile) {
		t.Errorf("an edit of an old version: %v", err)
	}
	if now, err = w.skills.Restore(t.Context(), w.acme, w.bo, made.ID, 2, 1); err != nil || now.Version != 3 {
		t.Fatalf("%+v %v", now, err)
	}
	w.expect(t, made.ID, 3, saved)
	_, versions, err := w.skills.History(t.Context(), w.acme, made.ID)
	if err != nil || len(versions) != 3 || versions[0].Number != 3 || versions[0].RestoredFrom != 1 || versions[1].RestoredFrom != 0 || versions[1].AuthorID != w.ana {
		t.Errorf("%+v %v", versions, err)
	}
	if _, err = w.skills.Restore(t.Context(), w.acme, w.bo, made.ID, 3, 9); !errors.Is(err, skills.ErrNoVersion) {
		t.Errorf("a version that isn't there: %v", err)
	}

	if now, err = w.skills.Archive(t.Context(), w.acme, w.ana, made.ID); err != nil || !now.Archived {
		t.Fatalf("%+v %v", now, err)
	}
	if _, err = w.skills.Edit(t.Context(), w.acme, w.bo, made.ID, 3, third, ""); !errors.Is(err, skills.ErrArchived) {
		t.Errorf("an edit of an archived skill: %v", err)
	}
	if now, err = w.skills.Unarchive(t.Context(), w.acme, w.bo, made.ID); err != nil || now.Archived || now.Version != 3 {
		t.Fatalf("%+v %v", now, err)
	}
}

func TestCreatingTwice(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	content := skills.Content{Description: "One", Instructions: "Two"}
	details := skills.Details{ID: newID(), Name: "tests", Content: content, Source: "the folder tests"}
	for range 2 {
		if made, err := w.skills.Create(t.Context(), w.acme, w.bo, details); err != nil || made.Version != 1 {
			t.Fatalf("%+v %v", made, err)
		}
	}
	if _, versions, err := w.skills.History(t.Context(), w.acme, details.ID); err != nil || len(versions) != 1 || versions[0].Source != "the folder tests" {
		t.Errorf("%+v %v", versions, err)
	}
	if _, err := w.skills.Create(t.Context(), w.acme, w.ana, details); !errors.Is(err, skills.ErrIDTaken) {
		t.Errorf("somebody else's ID: %v", err)
	}
	if _, err := w.skills.Create(t.Context(), w.other, w.ana, details); !errors.Is(err, skills.ErrIDTaken) {
		t.Errorf("an ID from another workspace: %v", err)
	}
	details.ID = newID()
	if _, err := w.skills.Create(t.Context(), w.acme, w.bo, details); !errors.Is(err, skills.ErrNameTaken) {
		t.Errorf("a name twice: %v", err)
	}
	if _, err := w.skills.Create(t.Context(), w.other, w.ana, details); err != nil {
		t.Errorf("the same name in another workspace: %v", err)
	}
}

func TestOnlyPeopleOfTheWorkspace(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	content := skills.Content{Description: "One", Instructions: "Two"}
	made := w.create(t, w.bo, "tests", content)
	changed := skills.Content{Description: "One", Instructions: "Three"}
	for name, try := range map[string]func(workspace, person, skill string) error{
		"edit": func(workspace, person, skill string) error {
			_, err := w.skills.Edit(t.Context(), workspace, person, skill, 1, changed, "")
			return err
		},
		"restore": func(workspace, person, skill string) error {
			_, err := w.skills.Restore(t.Context(), workspace, person, skill, 1, 1)
			return err
		},
		"archive": func(workspace, person, skill string) error {
			_, err := w.skills.Archive(t.Context(), workspace, person, skill)
			return err
		},
	} {
		// Bo doesn't belong to the other workspace. Ana does, but the skill isn't there.
		if err := try(w.other, w.bo, made.ID); !errors.Is(err, members.ErrNotFound) {
			t.Errorf("%s by a stranger: %v", name, err)
		}
		if err := try(w.other, w.ana, made.ID); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s through another workspace: %v", name, err)
		}
		if err := try(w.acme, w.ana, "x"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s of no ID: %v", name, err)
		}
	}
	if _, _, err := w.skills.Read(t.Context(), w.other, made.ID, 1); !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("reading through another workspace: %v", err)
	}
	if _, _, err := w.skills.History(t.Context(), w.other, made.ID); !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("the history through another workspace: %v", err)
	}
	if list, err := w.skills.List(t.Context(), w.other); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	w.expect(t, made.ID, 1, content)
}

func TestWhatASkillMayContain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	good := skills.Content{Description: "One", Instructions: "Two"}
	for name, want := range map[string]error{
		"Database": skills.ErrInvalidName, "a b": skills.ErrInvalidName, "-a": skills.ErrInvalidName, "a--b": skills.ErrInvalidName,
		"../a": skills.ErrInvalidName, "": skills.ErrInvalidName, strings.Repeat("a", 65): skills.ErrInvalidName, strings.Repeat("a", 64): nil,
	} {
		if _, err := w.skills.Create(t.Context(), w.acme, w.bo, skills.Details{ID: newID(), Name: name, Content: good}); !errors.Is(err, want) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	made := w.create(t, w.bo, "tests", good)
	files := func(paths ...string) (c skills.Content) {
		c = good
		for _, path := range paths {
			c.Files = append(c.Files, skills.File{Path: path, Text: path})
		}
		return c
	}
	big := strings.Repeat("a", 200_000)
	many := make([]string, 51)
	for i := range many {
		many[i] = strings.Repeat("a", i+1)
	}
	for name, try := range map[string]struct {
		content skills.Content
		want    error
	}{
		"no sentence":        {skills.Content{Instructions: "Two"}, skills.ErrInvalidDescription},
		"two lines":          {skills.Content{Description: "One\nTwo", Instructions: "Two"}, skills.ErrInvalidDescription},
		"a long sentence":    {skills.Content{Description: strings.Repeat("ä", 301), Instructions: "Two"}, skills.ErrInvalidDescription},
		"no instructions":    {skills.Content{Description: "One", Instructions: " \n"}, skills.ErrInvalidInstructions},
		"too long":           {skills.Content{Description: "One", Instructions: big + "a"}, skills.ErrInvalidInstructions},
		"upwards":            {files("../a"), skills.ErrInvalidPath},
		"upwards inside":     {files("a/../../b"), skills.ErrInvalidPath},
		"a full path":        {files("/etc/passwd"), skills.ErrInvalidPath},
		"Windows":            {files(`a\b`), skills.ErrInvalidPath},
		"a drive":            {files("C:a"), skills.ErrInvalidPath},
		"hidden":             {files(".git/config"), skills.ErrInvalidPath},
		"nothing":            {files(""), skills.ErrInvalidPath},
		"a folder":           {files("a/"), skills.ErrInvalidPath},
		"a new line":         {files("a\nb"), skills.ErrInvalidPath},
		"ends with a dot":    {files("a."), skills.ErrInvalidPath},
		"a long path":        {files(strings.Repeat("a", 201)), skills.ErrInvalidPath},
		"twice":              {files("a.md", "A.md"), skills.ErrPathTaken},
		"file and folder":    {files("a", "A/b"), skills.ErrPathTaken},
		"folder and file":    {files("a/b", "a"), skills.ErrPathTaken},
		"our own file":       {files("skill.md"), skills.ErrPathTaken},
		"not text":           {skills.Content{Description: "One", Instructions: "Two", Files: []skills.File{{Path: "a", Text: "\x00"}}}, skills.ErrInvalidFile},
		"many files":         {files(many...), skills.ErrTooManyFiles},
		"too large together": {skills.Content{Description: "One", Instructions: "Two", Files: []skills.File{{"a", big}, {"b", big}, {"c", big}, {"d", big}, {"e", big}}}, skills.ErrTooLarge},
	} {
		if _, err := w.skills.Edit(t.Context(), w.acme, w.bo, made.ID, 1, try.content, ""); !errors.Is(err, try.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if now, err := w.skills.Edit(t.Context(), w.acme, w.bo, made.ID, 1, files("scripts/a b (1).sh", "references/notes_2.md", "SKILL/skill.md"), ""); err != nil || now.Version != 2 {
		t.Errorf("%+v %v", now, err)
	}
}

func TestTwoEditsAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	made := w.create(t, w.bo, "tests", skills.Content{Description: "One", Instructions: "Two"})
	var wait sync.WaitGroup
	errs := make([]error, 2)
	for i, person := range []string{w.ana, w.bo} {
		wait.Go(func() {
			_, errs[i] = w.skills.Edit(t.Context(), w.acme, person, made.ID, 1, skills.Content{Description: "One", Instructions: person}, "")
		})
	}
	wait.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), skills.ErrChangedMeanwhile) {
		t.Errorf("%v", errs)
	}
	if now, versions, err := w.skills.History(t.Context(), w.acme, made.ID); err != nil || now.Version != 2 || len(versions) != 2 {
		t.Errorf("%+v %+v %v", now, versions, err)
	}
}

type world struct {
	skills               *skills.Service
	pool                 *pgxpool.Pool
	ana, bo, acme, other string // Ana owns both workspaces, and Bo is a member of Acme
}

func newWorld(t *testing.T) *world {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log, people := events.New(pool), accounts.New(pool, true)
	w := &world{skills: skills.New(pool, log), pool: pool}
	for name, id := range map[string]*string{"Ana": &w.ana, "Bo": &w.bo} {
		account, _, err := people.SignUp(t.Context(), name, strings.ToLower(name)+"@example.com", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		*id = account.ID
	}
	places := workspaces.New(pool, log)
	for name, id := range map[string]*string{"Acme": &w.acme, "Other": &w.other} {
		made, err := places.Create(t.Context(), w.ana, name)
		if err != nil {
			t.Fatal(err)
		}
		*id = made.ID
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", w.acme, w.bo); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) create(t *testing.T, person, name string, content skills.Content) skills.Skill {
	t.Helper()
	made, err := w.skills.Create(t.Context(), w.acme, person, skills.Details{ID: newID(), Name: name, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func (w *world) expect(t *testing.T, skillID string, number int, want skills.Content) {
	t.Helper()
	if want.Files == nil {
		want.Files = []skills.File{}
	}
	version, got, err := w.skills.Read(t.Context(), w.acme, skillID, number)
	if err != nil || version.Number != number || !reflect.DeepEqual(got, want) {
		t.Errorf("version %d: %+v %+v %v\nwant %+v", number, version, got, err, want)
	}
}

func newID() string {
	id := pgtype.UUID{Valid: true}
	rand.Read(id.Bytes[:])
	return id.String()
}

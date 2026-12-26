package skills_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"workbench/internal/computers"
	"workbench/internal/events"
	"workbench/internal/projects"
	"workbench/internal/runs"
	"workbench/internal/skills"
	"workbench/internal/tickets"
)

func TestImportedSkillThroughTwoAgents(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ctx, all := t.Context(), w.skills
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	log := all.TestLog()
	queue := runs.New(w.pool, log, tickets.Rights{})
	board := tickets.New(w.pool, log, queue)
	var home string
	must(w.pool.QueryRow(ctx, "SELECT id::text FROM channels WHERE workspace_id=$1 ORDER BY created_at LIMIT 1", w.acme).Scan(&home))
	project, err := projects.New(w.pool, log).Create(ctx, w.acme, w.ana, newID(), "App", "APP", home)
	must(err)
	type agent struct {
		owner, id, ticket string
		computer          computers.Known
		count             int64
	}
	setup := func(owner string) *agent {
		a := &agent{owner: owner, id: w.agent(t, w.acme, owner)}
		a.computer.WorkspaceID = w.acme
		must(w.pool.QueryRow(ctx, "SELECT computer_id::text FROM agents WHERE id=$1", a.id).Scan(&a.computer.ID))
		_, err := w.pool.Exec(ctx, `
			INSERT INTO approved_folders (computer_id, workspace_id, project_id, approval_id, folder)
			VALUES ($1, $2, $3, gen_random_uuid(), 'app')`, a.computer.ID, w.acme, project.ID)
		must(err)
		ticket, err := board.Create(ctx, w.acme, owner, project.ID, newID(), "Check notes", "", tickets.Backlog)
		must(err)
		a.ticket = ticket.ID
		return a
	}
	ana, bo := setup(w.ana), setup(w.bo)
	id := newID()
	versions := map[int]skills.Content{}
	sources := map[int]string{}
	recorded := map[string]runs.Skill{}
	expected := func(n int) runs.Skill {
		return runs.Skill{ID: id, Name: "notes", Number: n, Description: versions[n].Description}
	}
	preview := func(a *agent, ticket string) runs.Offer {
		offer, err := queue.Preview(ctx, w.acme, a.owner, ticket, a.id, "", nil)
		must(err)
		return offer
	}
	last, err := log.Last(ctx, w.acme)
	must(err)
	// Check both views of the assignment, the next approval question and every
	// previous run, including those that have not yet been picked up.
	check := func(latest, first, second int, archived bool, change events.Kind) {
		t.Helper()
		news, err := log.After(ctx, w.acme, last)
		must(err)
		var updates []events.Kind
		for _, event := range news {
			last = event.Number
			if event.Kind == events.SkillsChanged || event.Kind == runs.Changed {
				updates = append(updates, event.Kind)
			}
		}
		if change == runs.Changed {
			if !slices.Contains(updates, runs.Changed) || slices.Contains(updates, events.SkillsChanged) {
				t.Fatalf("run update: %v", updates)
			}
		} else if change == "" && len(updates) != 0 || change != "" && !slices.Equal(updates, []events.Kind{change}) {
			t.Fatalf("page heard %v, want %q", updates, change)
		}
		list, err := all.List(ctx, w.acme)
		must(err)
		if latest == 0 {
			if len(list) != 0 {
				t.Fatal("preview saved a skill")
			}
		} else {
			current, history, err := all.History(ctx, w.acme, id)
			must(err)
			if len(list) != 1 || list[0] != current || current.Version != latest || current.Archived != archived || len(history) != latest {
				t.Fatalf("list %v, history %v", list, history)
			}
			for i, step := range history {
				n := latest - i
				if step.Number != n || step.Source != sources[n] || n == 3 && step.RestoredFrom != 1 {
					t.Fatalf("version %d: %+v", n, step)
				}
				w.expect(t, id, n, versions[n])
			}
		}
		users, err := all.Users(ctx, w.acme, id)
		must(err)
		accepted := map[string]int{}
		for _, user := range users {
			accepted[user.AgentID] = user.Accepted
		}
		for a, n := range map[*agent]int{ana: first, bo: second} {
			given, err := all.OfAgent(ctx, w.acme, a.id)
			must(err)
			next := preview(a, a.ticket).Gets.Skills
			if accepted[a.id] != n {
				t.Fatalf("skill page: %v, want %s on %d", users, a.id, n)
			}
			if n == 0 {
				if len(given)+len(next) != 0 {
					t.Fatal("unassigned skill", given, next)
				}
			} else if len(given) != 1 || given[0].Accepted != n || given[0].Skill != list[0] || !slices.Equal(next, []runs.Skill{expected(n)}) {
				t.Fatalf("agent %s: %v, preview %v, want %d", a.id, given, next, n)
			}
		}
		for run, want := range recorded {
			sent, err := queue.Sent(ctx, w.acme, w.ana, run)
			must(err)
			if !slices.Equal(sent.Skills, []runs.Skill{want}) {
				t.Fatalf("run %s: %v, want %v", run, sent.Skills, want)
			}
		}
	}
	const address = "https://github.com/acme/notes"
	review := func(n int, revision, description, instructions, script string) {
		files := []skills.File{
			{Path: "SKILL.md", Text: instructions}, {Path: "empty.txt"}, {Path: "scripts/list.sh", Text: script},
			{Path: "odd?.txt"}, {Path: "picture", Text: "a\x00b"}, {Path: "huge", Text: strings.Repeat("x", 200001)},
		}
		all.PretendGitHub(t, revision, files...)
		got, err := all.FromGitHub(ctx, w.ana, address)
		must(err)
		omitted := []skills.LeftOut{{Path: "odd?.txt", Why: skills.BadName}, {Path: "picture", Why: skills.NotText}, {Path: "huge", Why: skills.Large}}
		if got.Folder != "notes" || got.Source != address+"/tree/"+revision || !slices.Equal(got.Files, files[:3]) || !slices.Equal(got.LeftOut, omitted) {
			t.Fatalf("review %d: %s, %v", n, got.Source, got.LeftOut)
		}
		sources[n] = got.Source
		versions[n] = skills.Content{Description: description, Instructions: got.Files[0].Text, Files: got.Files[1:]}
	}
	give := func(a *agent, n int) {
		_, err := all.Give(ctx, w.acme, a.owner, a.id, id, n)
		must(err)
	}
	start := func(a *agent, n int) string {
		ticket, err := board.Create(ctx, w.acme, a.owner, project.ID, newID(), "Write notes", "", tickets.Backlog)
		must(err)
		offer := preview(a, ticket.ID)
		if !slices.Equal(offer.Gets.Skills, []runs.Skill{expected(n)}) {
			t.Fatal(offer.Gets.Skills)
		}
		todo := tickets.Todo
		_, err = board.Change(ctx, w.acme, ticket.ID, a.owner, tickets.Changes{Status: &todo, AgentID: &a.id, Yes: &offer.Yes, Seen: offer.Seen})
		must(err)
		list, err := queue.OfTicket(ctx, w.acme, a.owner, ticket.ID)
		must(err)
		if len(list) != 1 || list[0].State != runs.Waiting || list[0].AgentID != a.id {
			t.Fatal(list)
		}
		recorded[list[0].ID] = expected(n)
		return list[0].ID
	}
	work := func(a *agent, run string) {
		a.count++
		taken, err := queue.Take(ctx, a.computer, runs.Taking{Question: runs.Question{Start: 1, Count: a.count}, Claim: newID(), Projects: []string{project.ID}, Places: 1})
		must(err)
		if taken == nil || taken.ID != run {
			t.Fatalf("wanted %s, took %v", run, taken)
		}
		text, err := queue.ForAgent(ctx, *taken)
		must(err)
		if !slices.Equal(text.Skills, []runs.Skill{recorded[run]}) {
			t.Fatalf("computer got %v for run %s", text.Skills, run)
		}
		n, err := queue.FetchSkill(ctx, a.computer, run, id)
		must(err)
		name, content, err := all.ForAgent(ctx, w.acme, id, n)
		must(err)
		if n != recorded[run].Number || name != "notes" || !reflect.DeepEqual(content, versions[n]) {
			t.Fatalf("run %s got %s version %d with %+v", run, name, n, content)
		}
		_, err = queue.End(ctx, a.computer, run, runs.Result{State: runs.Finished})
		must(err)
	}

	review(1, strings.Repeat("a", 40), "First release", "Write notes.", "echo first")
	check(0, 0, 0, false, "")
	details := skills.Details{ID: id, Name: "notes", Content: versions[1], Source: sources[1]}
	_, err = all.Create(ctx, w.acme, w.ana, details)
	must(err)
	check(1, 0, 0, false, events.SkillsChanged)
	details.ID = newID()
	if _, err = all.Create(ctx, w.acme, w.bo, details); !errors.Is(err, skills.ErrNameTaken) {
		t.Fatal(err)
	}
	check(1, 0, 0, false, "")
	give(ana, 1)
	check(1, 1, 0, false, events.SkillsChanged)
	give(bo, 1)
	check(1, 1, 1, false, events.SkillsChanged)
	first := start(ana, 1)
	check(1, 1, 1, false, runs.Changed)
	work(ana, first)
	check(1, 1, 1, false, runs.Changed)

	review(2, strings.Repeat("b", 40), "Next release", "Write shorter notes.", "echo second")
	check(1, 1, 1, false, "")
	_, err = all.Edit(ctx, w.acme, w.bo, id, 1, versions[2], sources[2])
	must(err)
	check(2, 1, 1, false, events.SkillsChanged)
	all.PretendGitHub(t, "")
	if _, err = all.FromGitHub(ctx, w.ana, address); !errors.Is(err, skills.ErrGitHubNotFound) {
		t.Fatal(err)
	}
	check(2, 1, 1, false, "")
	give(ana, 2)
	check(2, 2, 1, false, events.SkillsChanged)
	waiting := start(ana, 2)
	check(2, 2, 1, false, runs.Changed)
	other := start(bo, 1)
	check(2, 2, 1, false, runs.Changed)
	work(bo, other)
	check(2, 2, 1, false, runs.Changed)
	versions[3], sources[3] = versions[1], sources[1]
	_, err = all.Restore(ctx, w.acme, w.ana, id, 2, 1)
	must(err)
	check(3, 2, 1, false, events.SkillsChanged)
	// The waiting run must still get version 2 even when neither agent has it.
	give(ana, 3)
	check(3, 3, 1, false, events.SkillsChanged)
	_, err = all.Archive(ctx, w.acme, w.ana, id)
	must(err)
	check(3, 3, 1, true, events.SkillsChanged)
	work(ana, waiting)
	check(3, 3, 1, true, runs.Changed)
	_, err = all.Unarchive(ctx, w.acme, w.ana, id)
	must(err)
	check(3, 3, 1, false, events.SkillsChanged)

	// Only the winning edit should appear in history or notify the page.
	drafts := []skills.Content{versions[3], versions[3]}
	drafts[0].Instructions = "Include examples."
	drafts[1].Instructions = "Include links."
	var wait sync.WaitGroup
	var errs [2]error
	for i, owner := range []string{w.ana, w.bo} {
		wait.Go(func() {
			_, errs[i] = all.Edit(ctx, w.acme, owner, id, 3, drafts[i], "")
		})
	}
	wait.Wait()
	for i, err := range errs {
		if err == nil {
			versions[4] = drafts[i]
		} else if !errors.Is(err, skills.ErrChangedMeanwhile) {
			t.Fatal(err)
		}
	}
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("concurrent edits: %v", errs)
	}
	check(4, 3, 1, false, events.SkillsChanged)
}

package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

// cantContinue says why a follow-up run doesn't go on with the earlier copy. The page has words for the
// reason. The error can name a path, so only the computer shows it.
type cantContinue struct {
	reason tool.Reason
	error
}

// goOn gives the earlier copy to a follow-up run. After an error, that copy stays as it was: people may
// have work in there. Whoever calls this must never discard it.
func (d desk) goOn(ctx context.Context, project string, run api.RunForRunner, chosen rules, tell func(tool.Event)) (copies.Copy, error) {
	note := func(text string, values ...any) {
		tell(tool.Event{Kind: tool.Note, Text: visible.Text(fmt.Sprintf(text, values...))})
	}
	ctx, cancel := context.WithTimeout(ctx, 2*makeLimit)
	defer cancel()
	further := copies.Further{Name: run.Continues.Folder, Project: project, From: chosen.From, Ticket: run.Ticket, Run: run.Number, RunID: localName(run)}
	switch err := d.notes.check(d.runsOf(further.Name)...); {
	case errors.Is(err, errSecretsLost):
		further.Fresh = true
	case err != nil:
		return copies.Copy{}, noCopy{err}
	}
	copy, err := d.copies.Continue(ctx, further)
	if errors.Is(err, copies.ErrNotSaved) && d.saveEarlier(further.Name) {
		copy, err = d.copies.Continue(ctx, further)
	}
	switch {
	case errors.Is(err, copies.ErrUnsaved):
		return copies.Copy{}, cantContinue{"copy-changed", err}
	case errors.Is(err, copies.ErrBranchGone):
		return copies.Copy{}, cantContinue{"branch-gone", err}
	case errors.Is(err, copies.ErrNotSaved):
		return copies.Copy{}, cantContinue{"not-saved", err}
	case err != nil:
		return copies.Copy{}, noCopy{err}
	}
	if err := d.copies.Prepare(ctx, copy.Name, "", 0, chosen.Read, nil); err != nil {
		d.keep(localName(run))
		return copies.Copy{}, noCopy{err}
	}
	if copy.New {
		why := "The earlier copy is gone"
		if copy.Aside != "" {
			why = "The program on this computer has ended since an earlier run got secrets, so nobody can check the earlier copy for them"
			d.say("The earlier copy is now %s. To remove it: %s copies --remove %s\n", quoted(copy.Aside), ProgramName(), copy.Aside)
		}
		note("%s, so this is a new one, from the branch %s at %.7s.", why, copy.Branch, copy.Start)
		if copy.Aside != "" {
			note("Files that aren't on the branch are only in the earlier copy, %s.", copy.Aside)
		}
		if chosen.Prepare != "" {
			note("The computer's prepare command didn't run, because an agent has worked on this branch.")
		}
	} else {
		note("Goes on in the copy %s, from the branch %s at %.7s.", copy.Name, copy.Branch, copy.Start)
	}
	if copy.Moved {
		note("Someone changed the branch since the earlier run. The agent goes on from there.")
	}
	if len(copy.MissingLarge) > 0 {
		note("%d large files were never downloaded on this computer. The agent has only their pointers.", len(copy.MissingLarge))
	}
	return copy.Copy, nil
}

// runsOf are the runs that worked in a copy.
func (d desk) runsOf(name string) []string {
	list, _ := d.copies.List() // Continue reports a problem with the list
	i := slices.IndexFunc(list, func(one copies.Copy) bool { return one.Name == name })
	if i < 0 {
		return nil
	}
	return runsIn(list[i])
}

// saveEarlier tries again to save a copy that its run couldn't. It needs the same proof as then.
func (d desk) saveEarlier(name string) bool {
	list, _ := d.copies.List()
	i := slices.IndexFunc(list, func(one copies.Copy) bool { return one.Name == name })
	if i < 0 {
		return false
	}
	work := d.keep(list[i].RunID)
	return work != nil && work.Saved
}

// leave is for a run whose agent never started: a new copy goes away, and an earlier one stays.
func (d desk) leave(copy copies.Copy, run api.RunForRunner) {
	if run.Continues != nil {
		d.keep(localName(run))
		return
	}
	d.discard(copy.Name, run.Id)
}

// remembering is an agent that notes at its end what its session has cost. The next run needs that.
type remembering struct {
	agent
	note func(end tool.End)
}

func (r remembering) End() tool.End {
	end := r.agent.End()
	r.note(end)
	return end
}

// memoryFor chooses the agent's memory: the one of the earlier run if it's still there and of the same tool, or
// a new one.
func memoryFor(coding tool.Tool, earlier copies.Session) (id string, goesOn bool) {
	if earlier.ID != "" && cmp.Or(tool.Name(earlier.Tool), tool.Claude) == coding.Name() && coding.Remembers(earlier.ID) {
		return earlier.ID, true
	}
	return newUUID(), false
}

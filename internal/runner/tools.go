package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"workbench/internal/mcp"
	"workbench/internal/runner/localtools"
)

// The commands for programs that agents can use as tools. Such a program runs outside every sandbox, so all of
// this works only in a terminal on this computer.

const aboutTools = `This runs with all your rights. It can read, change and delete every file that you can,
and send it anywhere, also when an agent gets a call wrong or was tricked into it.
Only a Workngn on this same computer stays closed to it. Beside one, it can't use Docker
or other programs for containers, or change what your terminal and your sign-in start.
It can still change other files that you start later, such as Git hooks or programs in
your home folder, and those then reach that Workngn too.
Only your own agents can use it, and only in runs that you start yourself.
Your yes counts for the checked files above. If one of them changes, also in an update,
it's off until you say yes again. What the program loads besides them isn't checked.`

// Tools lists the programs, and looks if one has changed.
func (r *Runner) Tools(ctx context.Context) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	list, err := r.store.loadTools(*computer)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		r.say("Your agents can't use any program on this computer as a tool.\nTo add one, run: %s tools add <name> <program> [arguments]\n", ProgramName())
		return nil
	}
	for _, one := range list {
		r.say("%s\n    %s\n    Arguments: %s\n", quoted(one.Name), one.Path, localtools.Words(one.Args))
		if changes := one.Changed(); len(changes) > 0 {
			r.say("    Off, because it isn't what you said yes to:\n    %s\n    To allow it again, add it once more with the same name.\n", strings.Join(changes, "\n    "))
		}
	}
	r.tellPrograms(ctx, *computer)
	return nil
}

// AddTool adds a program after a yes, or takes a new yes for one that has changed.
func (r *Runner) AddTool(ctx context.Context, name, program string, args []string) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	list, err := r.store.loadTools(*computer)
	if err != nil {
		return err
	}
	found, err := r.lookAtTool(name, program, args)
	if err != nil {
		return err
	}
	at := named(list, found.Name)
	if at < 0 && len(list) >= mostTools {
		return fmt.Errorf("this computer already has %d programs for agents. Remove one first", mostTools)
	}
	r.say("\nName:       %s\nProgram:    %s\n", quoted(found.Name), found.Path)
	r.say("Arguments:  %s\n", strings.Join(append([]string{}, eachArgument(found.Args)...), "\n            "))
	r.say("Checked:    %s\n", strings.Join(filePaths(found), "\n            "))
	if others := found.Unchecked(); len(others) > 0 {
		r.say("Not checked: %s\n            These can change without a new yes, because they look like data.\n", strings.Join(others, "\n            "))
	}
	r.say("It starts in your home folder, and gets no key.\n")
	if at >= 0 {
		if changes := found.Since(list[at]); len(changes) > 0 {
			r.say("\nSince your last yes:\n    %s\n", strings.Join(changes, "\n    "))
		} else {
			r.say("\nNothing has changed since your last yes.\n")
		}
	}
	r.say("\n%s\n\n", aboutTools)
	w := openWindow(r.in, r.out)
	if !w.isYes(ctx, "Add it?") {
		r.say("\n")
		return w.cancelled(errors.New("nothing was added"))
	}
	// The question can stay open for hours.
	if now, err := r.lookAtTool(name, program, args); err != nil {
		return err
	} else if len(now.Since(found)) > 0 {
		return errors.New("the program changed in the meantime, so nothing was added. Try again")
	}
	r.say("\nIt starts now, to see what it can do.\n")
	actions, leftOut, err := r.actionsOf(ctx, found)
	if err != nil {
		return err
	}
	err = r.changeTools(ctx, *computer, func(list []localtools.Program) ([]localtools.Program, error) {
		found.ID, found.Levels = newUUID(), map[string]localtools.Choice{}
		if at := named(list, found.Name); at >= 0 {
			if list[at].Path == found.Path { // agents keep it, and an action that is the same keeps its choice
				found.ID, found.Levels = list[at].ID, list[at].Levels
			}
			list[at] = found
			return list, nil
		}
		if len(list) >= mostTools {
			return nil, fmt.Errorf("this computer already has %d programs for agents. Remove one first", mostTools)
		}
		return append(list, found), nil
	})
	if err != nil {
		return err
	}
	r.showActions(found, actions, leftOut)
	r.say("\nAdded. No agent has it yet: turn it on for one of your agents on the page.\n")
	r.tellPrograms(ctx, *computer)
	return nil
}

func eachArgument(args []string) (all []string) {
	for _, arg := range args {
		all = append(all, localtools.Words([]string{arg}))
	}
	if all == nil {
		all = []string{"none"}
	}
	return all
}

func filePaths(p localtools.Program) (all []string) {
	for _, file := range p.Files {
		all = append(all, file.Path)
	}
	return all
}

// lookAtTool also refuses what an agent could have written.
func (r *Runner) lookAtTool(name, program string, args []string) (localtools.Program, error) {
	found, err := localtools.Look(name, program, args)
	if err != nil {
		return found, fmt.Errorf("%w. Check the program name, path and arguments", err)
	}
	copies := filepath.Join(r.home, "workbench-runs")
	for _, file := range found.Files {
		if inside, err := holds(copies, file.Path); err == nil && inside {
			return found, errors.New("this lies in the folder where agents work, so an agent could have written it. Choose a program outside that folder")
		}
	}
	return found, nil
}

// actionsOf starts a program that the person said yes to, only to ask what it can do.
func (r *Runner) actionsOf(ctx context.Context, program localtools.Program) (list []mcp.Action, leftOut int, err error) {
	folder, err := os.MkdirTemp(r.store.folder, "tool-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(folder)
	running, err := localtools.Start(localtools.Place{Helper: r.Helper, Run: "tool-" + newUUID(), Record: filepath.Join(folder, "program.json"), Longest: time.Minute}, program)
	if err != nil {
		return nil, 0, fmt.Errorf("%w. Check that you can start this program from your terminal", err)
	}
	defer running.Close()
	list, leftOut, err = running.Actions(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("%w. Check that this program works as a tool with these arguments", err)
	}
	return list, leftOut, nil
}

// toolByName finds one, and what it can do now.
func (r *Runner) toolByName(ctx context.Context, name string) (computer *saved, program localtools.Program, actions []mcp.Action, leftOut int, err error) {
	computer, err = r.connectedComputer()
	if err != nil {
		return nil, program, nil, 0, err
	}
	list, err := r.store.loadTools(*computer)
	if err != nil {
		return nil, program, nil, 0, err
	}
	at := named(list, name)
	if at < 0 {
		return nil, program, nil, 0, noTool(name)
	}
	actions, leftOut, err = r.actionsOf(ctx, list[at])
	var changed *localtools.ChangedError
	if errors.As(err, &changed) {
		err = fmt.Errorf("%s isn't what you said yes to:\n    %s\nTo allow it again, add it once more with the same name", quoted(list[at].Name), strings.Join(changed.Changes, "\n    "))
	}
	return computer, list[at], actions, leftOut, err
}

func noTool(name string) error {
	return fmt.Errorf("there is no program with the name %s. To see the list, run: %s tools", quoted(name), ProgramName())
}

var levelWords = map[mcp.Level]string{mcp.Allowed: "allowed", mcp.NeedsApproval: "needs approval", mcp.Blocked: "blocked"}

func (r *Runner) showActions(program localtools.Program, actions []mcp.Action, leftOut int) {
	r.say("\nWhat %s can do, in its own words:\n\n", quoted(program.Name))
	for _, one := range actions {
		r.say("%s, %s\n", quoted(one.Name), levelWords[program.Level(one)])
		for line := range strings.Lines(one.Description) {
			r.say("    %s\n", strings.TrimRight(line, "\n"))
		}
		var fields []string
		for _, field := range one.Fields {
			fields = append(fields, field.Name)
		}
		if len(fields) > 0 {
			r.say("    Takes: %s\n", strings.Join(fields, ", "))
		}
	}
	if leftOut > 0 {
		r.say("\n%d more can't be used, because they don't follow the rules for tools.\n", leftOut)
	}
	r.say("\nWhat needs approval, you allow on the page each time, if the project's rules on this computer permit that:\n%s rules <project> --change\nTo choose for one action, run: %s tools set <name> <action> <allowed, approval or blocked>\n", ProgramName(), ProgramName())
}

// ShowTool lists what a program can do.
func (r *Runner) ShowTool(ctx context.Context, name string) error {
	_, program, actions, leftOut, err := r.toolByName(ctx, name)
	if err != nil {
		return err
	}
	r.showActions(program, actions, leftOut)
	return nil
}

// SetTool chooses what agents may do with an action. It counts at once, also for a run at work.
func (r *Runner) SetTool(ctx context.Context, name, action, level string) error {
	chosen := mcp.Level(level)
	if levelWords[chosen] == "" {
		return errors.New("choose allowed, approval or blocked")
	}
	computer, program, actions, _, err := r.toolByName(ctx, name)
	if err != nil {
		return err
	}
	return r.setAction(ctx, *computer, program, actions, action, chosen)
}

func (r *Runner) setAction(ctx context.Context, computer saved, program localtools.Program, actions []mcp.Action, action string, chosen mcp.Level) error {
	at := slices.IndexFunc(actions, func(one mcp.Action) bool { return one.Name == action })
	if at < 0 {
		return fmt.Errorf("%s has no action with the name %s. To see its actions, run: %s tools show <name>", quoted(program.Name), quoted(action), ProgramName())
	}
	if chosen == mcp.Allowed {
		r.say("\n%s: %s\n\n%s\n\nYour agents then do this without asking, as often as they want, with all your rights.\n", quoted(program.Name), quoted(actions[at].Name), actions[at].Description)
		w := openWindow(r.in, r.out)
		if !w.isYes(ctx, "Allow it?") {
			r.say("\n")
			return w.cancelled(errors.New("nothing was changed"))
		}
	}
	err := r.changeTools(ctx, computer, func(list []localtools.Program) ([]localtools.Program, error) {
		now := slices.IndexFunc(list, func(one localtools.Program) bool { return one.ID == program.ID })
		if now < 0 || len(list[now].Since(program)) > 0 {
			return nil, errors.New("the program was changed or removed in the meantime, so nothing was changed")
		}
		if list[now].Levels == nil {
			list[now].Levels = map[string]localtools.Choice{}
		}
		list[now].Levels[action] = localtools.Choice{Level: chosen, Print: actions[at].Print}
		return list, nil
	})
	if err != nil {
		return err
	}
	r.say("\n%s of %s: %s.\n", action, quoted(program.Name), levelWords[chosen])
	return nil
}

// RemoveTool takes a program away. A run at work can't call it any more.
func (r *Runner) RemoveTool(ctx context.Context, name string) error {
	computer, err := r.connectedComputer()
	if err != nil {
		return err
	}
	gone := ""
	err = r.changeTools(ctx, *computer, func(list []localtools.Program) ([]localtools.Program, error) {
		at := named(list, name)
		if at < 0 {
			return nil, noTool(name)
		}
		gone = list[at].Name
		return slices.Delete(list, at, at+1), nil
	})
	if err != nil {
		return err
	}
	r.say("Removed. Agents can't use %s any more. The program itself is still on this computer.\n", quoted(gone))
	r.tellPrograms(ctx, *computer)
	return nil
}

func (r *Runner) tellPrograms(ctx context.Context, computer saved) {
	if err := r.syncPrograms(ctx, computer); err != nil {
		r.warn("The page may show an older list. %s\n", TerminalProblem(err))
	}
}

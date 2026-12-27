package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/area"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

const (
	makeLimit    = 10 * time.Minute // for making the copy, and again for checking it after the prepare command
	prepareLimit = 10 * time.Minute // for the prepare command
	saveLimit    = 2 * time.Minute
	mostNames    = 20 // of files, in one list for the page
)

// desk gives each run its own copy of the project, and saves what the agent did there.
type desk struct {
	copies  *copies.Copies
	home    func(run string) string   // our own folder of a run. Its list of programs is the proof that nobody works any more
	allowed func(project string) bool // whether the person still allows us to touch this project
	// rights says if a ticket's project may still use its folder, and if people may read the changed lines.
	rights        func(folder, ticket string) (allowed, shown bool)
	helper        []string // our own program, which looks after the prepare command
	say           func(format string, args ...any)
	prepareFailed func(name, command string, err error, last *tail) // only for the desktop app
	// saveProject shows people the project's file that an agent gets. Without it, no agent gets one.
	saveProject func(ctx context.Context, run, name, text string) error
	// values are those that must stay on this computer, such as the person's API key and the secrets of an agent.
	// The error can be about these runs alone, see Runner.values.
	values func(ctx context.Context, runs []string) ([]string, error)
	notes  *secretNotes // which runs got secrets
	// The folders with what Codex, OpenCode and Kimi remember, see tidyMemory.
	codex, openCode, kimi string
}

func (r *Runner) desk(home func(string) string, own Key) (desk, error) {
	c, err := copies.New(filepath.Join(r.home, "workbench-runs"), r.store.folder)
	self, err2 := os.Executable()
	return desk{copies: c, home: home, helper: []string{self, HelperCommand}, allowed: r.allowsPath, rights: r.rightsOf, say: r.say,
		prepareFailed: r.tellPrepareFailure,
		values:        r.values(own), notes: r.secretNotes(), codex: r.codexFolder(), openCode: r.openCodeFolder(), kimi: r.kimiFolder()}, errors.Join(err, err2)
}

// allowsPath says if a project's folder is still approved, and still the same.
func (r *Runner) allowsPath(path string) bool {
	computer, err := r.connectedComputer()
	if err != nil {
		return false
	}
	list, err := r.store.loadFolders(*computer)
	return err == nil && slices.ContainsFunc(list, func(one approval) bool { return one.Folder.Path == path && r.stillThere(one.Folder) == nil })
}

// rightsOf says if the project of a ticket, such as APP-12, may still use a folder, and if the person has
// switched on that people can read its changed lines. Two projects can share one folder, and each has
// its own yes. If anything isn't clear, that is a no.
func (r *Runner) rightsOf(folder, ticket string) (allowed, shown bool) {
	computer, err := r.connectedComputer()
	if err != nil {
		return false, false
	}
	list, err := r.store.loadFolders(*computer)
	if err != nil {
		return false, false
	}
	prefix, _, _ := strings.Cut(ticket, "-")
	list = slices.DeleteFunc(list, func(one approval) bool { return one.Prefix != prefix || one.Folder.Path != folder })
	if len(list) != 1 || r.stillThere(list[0].Folder) != nil {
		return false, false
	}
	return true, list[0].Rules != nil && list[0].Rules.Show
}

// noCopy says why there is no copy. The reason can name a path.
type noCopy struct{ error }

// notPrepared says why the prepare command didn't work. It can name a path too.
type notPrepared struct{ error }

// prepare makes the copy for a run, as the rules say. tell gets what people can read in the log.
func (d desk) prepare(ctx context.Context, project string, run api.RunForRunner, chosen rules, tell func(tool.Event)) (copies.Copy, error) {
	return d.prepareWith(ctx, project, run, chosen, tell, d.install)
}

type installer func(context.Context, copies.Copy, string, string) error

func (d desk) prepareWith(ctx context.Context, project string, run api.RunForRunner, chosen rules, tell func(tool.Event), install installer) (copies.Copy, error) {
	note := func(text string, values ...any) {
		tell(tool.Event{Kind: tool.Note, Text: visible.Text(fmt.Sprintf(text, values...))})
	}
	if ofAnAgent(chosen.From) { // the rules refuse it too
		return copies.Copy{}, noCopy{errBranchOfAnAgent}
	}
	making, cancel := context.WithTimeout(ctx, makeLimit)
	defer cancel()
	made, err := d.copies.Make(making, copies.Order{Project: project, From: chosen.From, Ticket: run.Ticket, Run: run.Number, RunID: run.Id})
	if err != nil {
		return made, noCopy{err}
	}
	note("Made a copy of %s, from %s at %.7s.", folderLabel(made.Project), made.From, made.Start)
	if made.Uncommitted {
		note("The project has changes that aren't committed. The agent doesn't have them.")
	}
	if len(made.MissingLarge) > 0 {
		note("%d large files were never downloaded on this computer. The agent has only their pointers.", len(made.MissingLarge))
	}
	installed := false
	switch {
	case chosen.Prepare == "":
	case chosen.From == "": // the open one can be anything, also an agent's work that someone looks at
		note("The computer's prepare command didn't run, because no branch is chosen in the computer's rules.")
	default:
		// The log says only whether it worked. The command and its output stay on this computer.
		note("Preparing the project, which can take some minutes. The agent hasn't started yet.")
		d.say("Preparing the copy %s: %s\n", quoted(made.Name), chosen.Prepare)
		if err := install(ctx, made, run.Id, chosen.Prepare); err != nil {
			if !errors.Is(ctx.Err(), context.Canceled) {
				note("The command that prepares the project didn't work. The agent never started, and nothing was spent.")
				err = notPrepared{err}
			}
			d.discard(made.Name, run.Id)
			return made, noCopy{err}
		}
		installed = true
		note("Prepared the copy.")
	}
	checking, cancel := context.WithTimeout(ctx, makeLimit)
	defer cancel()
	if installed {
		err = d.copies.AfterInstall(checking, made.Name, chosen.Read)
	} else {
		err = d.copies.Prepare(checking, made.Name, "", 0, chosen.Read, nil)
	}
	if err != nil {
		d.discard(made.Name, run.Id)
		return made, noCopy{err}
	}
	return made, nil
}

// prepareRecord is the list of the programs that the prepare command started. It is there from before the
// start until we know that all of them have ended, also after a crash.
func (d desk) prepareRecord(run string) string {
	return filepath.Join(d.home(run), "own", "prepare.json")
}

// install runs the prepare command in a new copy, with all rights of the person, except that a Workngn on this
// computer stays closed to it. When it returns, everything
// that it started has ended, or the record is still there and nobody touches the copy.
func (d desk) install(ctx context.Context, made copies.Copy, run, command string) (err error) {
	var last tail
	defer func() {
		if err != nil && !errors.Is(err, context.Canceled) && d.prepareFailed != nil {
			d.prepareFailed(made.Name, command, err, &last)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, prepareLimit)
	defer cancel()
	env := slices.DeleteFunc(os.Environ(), func(setting string) bool { return strings.HasPrefix(setting, "GIT_") })
	// The copies may lie in another project, for example one for the whole home folder.
	env = append(env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(made.Folder), "PWD="+made.Folder)
	program, err := process.Start(process.Command{
		Helper: d.helper, Area: area.Light, Run: run, Record: d.prepareRecord(run), Path: "/bin/sh", Args: []string{"-c", command}, Env: env,
		Folder: made.Folder, Folders: []string{made.Folder, made.Temp}, Grace: 3 * time.Second, Longest: prepareLimit + time.Minute,
	})
	if err != nil {
		return err
	}
	program.Stdin.Close()
	defer context.AfterFunc(ctx, program.Stop)()
	var reading sync.WaitGroup
	reading.Go(func() { io.Copy(&last, program.Stdout) })
	reading.Go(func() { io.Copy(&last, program.Stderr) })
	reading.Wait()
	end := program.Wait()
	if len(end.Left) == 0 {
		if err := os.Remove(d.prepareRecord(run)); err != nil {
			return err
		}
	}
	return d.installResult(ctx.Err(), end, &last)
}

func (d desk) installResult(stopped error, end process.End, last *tail) error {
	if len(end.Left) == 0 {
		switch {
		case errors.Is(stopped, context.DeadlineExceeded):
			return d.failed(fmt.Errorf("the prepare command took longer than %.0f minutes. Choose a shorter command", prepareLimit.Minutes()), last)
		case stopped != nil:
			return stopped
		}
	}
	if err := prepared(end); err != nil {
		return d.failed(err, last)
	}
	return nil
}

// tellPrepareFailure keeps the command and its output out of the run log.
func (r *Runner) tellPrepareFailure(name, command string, err error, last *tail) {
	if r.app == nil {
		return
	}
	text := fmt.Sprintf("Couldn't prepare %s. The command was:\n%s\n%s", name, command, visible.Text(Sentence(err)))
	if len(last.text) > 0 {
		text += "\nLast lines:\n" + last.lines()
	}
	r.tell("prepareFailed", fields{"text": text})
}

// failed shows the owner the last lines of the prepare command, and what they may mean.
func (d desk) failed(err error, last *tail) error {
	lines := last.lines()
	d.say("The prepare command ended with:\n%s", lines)
	if home, err := os.UserHomeDir(); err == nil {
		if why := area.Why(home, last.text); why != "" {
			d.say("%s.\n", why)
		}
	}
	// Nobody can answer it. A question at the end is a clue, not a proof.
	output := strings.ToLower(strings.TrimSpace(lines))
	if strings.HasSuffix(output, "?") || strings.Contains(output, "[y/n]") ||
		strings.Contains(output, "(y/n)") || strings.Contains(output, "yes/no") {
		return fmt.Errorf("%w. It may need an answer. Choose a command that runs without asking", err)
	}
	return err
}

// prepared says why the prepare command didn't work, or nothing if it did.
func prepared(end process.End) error {
	switch {
	case len(end.Left) > 0:
		return fmt.Errorf("%d programs of the prepare command still work", len(end.Left))
	case end.TooMany > 0:
		return fmt.Errorf("the prepare command had %d programs at once, which is too many for one run", end.TooMany)
	case end.Code != 0 && end.NoRoom:
		return errors.New("too many programs are running on this computer. Close some and try again")
	case end.HelperLost:
		return errors.New("the runner lost contact with the helper and can't tell how the prepare command ended")
	case end.TooLong:
		return errors.New("the prepare command exceeded its time limit. Choose a shorter command")
	case end.Code < 0:
		return errors.New("the prepare command was ended by force")
	case end.Code == 127:
		return errors.New("the prepare command ended with the error 127. A program may be missing. Check that it is installed and on the runner's PATH")
	case end.Code != 0:
		return fmt.Errorf("the prepare command ended with the error %d. Run the command in a fresh copy of the chosen branch to check what failed", end.Code)
	}
	return nil
}

// tail keeps the end of an output.
type tail struct {
	mu   sync.Mutex
	text []byte
}

func (t *tail) Write(more []byte) (int, error) {
	const most = 4000
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, more...)
	t.text = slices.Clone(t.text[max(0, len(t.text)-most):])
	return len(more), nil
}

// lines returns the last ones, without anything that could change the terminal.
func (t *tail) lines() (shown string) {
	all := strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(t.text), "")), "\n")
	for _, line := range all[max(0, len(all)-15):] {
		shown += "    " + visible.Text(line) + "\n"
	}
	return shown
}

// discard is for a copy where no agent has worked. Remove still refuses to delete anything new.
func (d desk) discard(name, run string) {
	if work := d.keep(run); work == nil || !work.Saved {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), saveLimit)
	defer cancel()
	if err := d.copies.Remove(ctx, name); err != nil {
		d.say("Couldn't remove the copy %s: %s.\n", quoted(name), visible.Text(err.Error()))
	}
}

// keep saves a run's work on its branch, and then removes our own folder of the run. It needs proof that
// no program of the run works any more. Without it, or after another error, everything stays where it is.
// It returns nothing if the run never had a copy. Asking again is safe.
func (d desk) keep(run string) *api.RunWork {
	ctx, cancel := context.WithTimeout(context.Background(), saveLimit) // also while the runner ends
	defer cancel()
	list, err := d.copies.List()
	i := slices.IndexFunc(list, func(one copies.Copy) bool { return one.RunID == run })
	if i < 0 {
		if err != nil {
			d.say("Couldn't read the list of copies: %s.\n", visible.Text(err.Error()))
			return work("", "", copies.Result{}, false, nil)
		}
		d.clear(run)
		return nil
	}
	mine := list[i]
	if mine.Stage == copies.Making { // we were killed, and nobody has worked there
		if err := d.copies.Remove(ctx, mine.Name); err != nil {
			d.say("Couldn't remove the copy %s: %s.\n", quoted(mine.Name), visible.Text(err.Error()))
			return nil
		}
		d.clear(run)
		return nil
	}
	result, err := d.save(ctx, mine)
	if err != nil {
		d.say("The agent's work isn't saved on a branch yet: %s.\nIt is still in %s\n", visible.Text(err.Error()), mine.Folder)
		stays := work(mine.Name, "", copies.Result{}, false, nil)
		if mine.Stage != copies.Saved && errors.Is(d.notes.check(runsIn(mine)...), errSecretsLost) { // whatever else is wrong, this stays
			stays.OnlyInFolder = new(api.SecretsLost)
			d.say("Take from there what you need. Then you can remove the copy: %s copies --remove %s\n", ProgramName(), mine.Entry()) // always letters, digits and hyphens
		}
		return stays
	}
	d.clear(run)
	d.say("The agent's work is in %s, on the branch %s.\n", mine.Folder, mine.Branch)
	clean, err := d.names(ctx, runsIn(mine))
	if err != nil { // then nobody can say what a name holds
		clean = func(string) string { return "[hidden]" }
	}
	saved := work(mine.Name, mine.Branch, result, true, clean)
	if saved.Secret != nil {
		d.say("These files hold a key of yours or a secret of the agent, so they are only in the folder and not on the branch: %s.\n", strings.Join(*saved.Secret, ", "))
	}
	return saved
}

func (d desk) save(ctx context.Context, mine copies.Copy) (copies.Result, error) {
	var gone process.Gone
	if mine.Stage != copies.Saved { // otherwise Save only repeats its result
		if !d.allowed(mine.Project) {
			return copies.Result{}, errors.New("the project's folder isn't approved any more")
		}
		var err error
		if gone, err = d.ended(mine); err != nil {
			return copies.Result{}, err
		}
	}
	if mine.Stage == copies.Saved {
		return d.copies.Save(ctx, mine.Name, gone, nil)
	}
	values, err := d.values(ctx, runsIn(mine))
	if err != nil {
		return copies.Result{}, fmt.Errorf("we can't make sure that no file holds a key or a secret: %w", err)
	}
	return d.copies.Save(ctx, mine.Name, gone, tool.NewKnown(values...).In)
}

// ended ends what is left of a copy's run, and proves that nothing is.
func (d desk) ended(mine copies.Copy) (process.Gone, error) {
	// The prepare command worked there before the agent, so its programs must have ended too.
	if _, err := process.CheckGone(d.prepareRecord(mine.RunID), mine.RunID); err != nil {
		return process.Gone{}, err
	}
	return process.CheckGone(tool.RecordPath(filepath.Join(d.home(mine.RunID), "own")), mine.RunID)
}

func (d desk) clear(run string) {
	if err := os.RemoveAll(d.home(run)); err != nil {
		d.say("Couldn't remove the agent's folder: %s.\n", err)
	}
}

// again does what an earlier try couldn't.
func (d desk) again() {
	list, _ := d.allCopies() // keep reports a problem with the list when it matters
	for _, one := range list {
		switch one.Stage {
		case copies.Made, copies.Ready:
			d.keep(one.RunID)
		case copies.Continuing: // we were killed before the next run got the copy
			if err := d.copies.Settle(context.Background(), one.Name); err != nil {
				d.say("Couldn't put the copy %s back: %s.\n", quoted(one.Name), visible.Text(err.Error()))
			}
		case copies.Removing: // it was already decided, and until it's done, no run can go on there
			if !d.allowed(one.Project) {
				continue
			}
			if err := d.copies.Remove(context.Background(), one.Entry()); err != nil {
				d.say("Couldn't remove the copy %s: %s.\n", quoted(one.Entry()), visible.Text(err.Error()))
			}
		}
	}
}

// work is what the server and the page learn. No path is in it, only names inside the project.
// The names can hold a known value too, so clean hides it.
func work(folder, branch string, result copies.Result, saved bool, clean func(string) string) *api.RunWork {
	all := &api.RunWork{ // the commit is empty if this start of the agent changed nothing
		Folder: folder, Branch: branch, Commit: result.Commit, Saved: saved, Files: len(result.Files), Hidden: result.HiddenCount,
		LeftOut: shortNames(result.LeftOut, clean), Hooks: shortNames(result.Hooks, clean), Unclear: shortNames(result.Unclear, clean),
	}
	if len(result.Secret) > 0 {
		names := shortNames(result.Secret, clean)
		all.Secret = &names
	}
	return all
}

// names returns what hides the values that we know now.
func (d desk) names(ctx context.Context, runs []string) (func(string) string, error) {
	values, err := d.values(ctx, runs)
	return tool.NewHider("", values...).Clean, err
}

func shortNames(all []string, clean func(string) string) []string {
	short := []string{}
	for _, name := range all[:min(len(all), mostNames)] {
		short = append(short, line(clean(name)))
	}
	if more := len(all) - mostNames; more > 0 {
		short = append(short, fmt.Sprintf("and %d more", more))
	}
	return short
}

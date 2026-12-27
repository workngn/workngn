package copies

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"workbench/internal/runner/tool"
)

// A follow-up run goes on in the copy of an earlier one, on the same branch. Between the two runs, the
// copy belongs to people: they may commit there, and they may have work that is in no commit.
//
// So we first take Git away from the copy, as during every run. Then nobody can commit any more while
// we look. Until everything is checked, the list still says that the copy belongs to the earlier run,
// and Settle puts everything back. After that, one single write gives the copy to the new run. From
// there on, Save is enough after a crash, as for every run.

var (
	// ErrUnsaved means that the copy, or the branch, isn't as a commit left it. Nothing was touched.
	ErrUnsaved = errors.New("there is work that isn't in a commit")
	// ErrBranchGone means that there is nothing to go on from.
	ErrBranchGone = errors.New("the branch with the earlier work is gone")
)

// Further says which copy goes on, and for which run.
type Further struct {
	Name    string // of the copy, such as APP-12-1
	Project string // the approved folder, with its full path
	From    string // where runs of this project start. It only matters if we forgot about the copy
	Ticket  string
	Run     int    // the number of the new run, or of the same one if it goes on after a question
	RunID   string // another one each time
	// Fresh means that nobody may go on in the earlier folder, or with the agent's memory. So there is a new copy
	// from the branch, and the earlier one is Kept.
	Fresh bool
}

// Continued is a copy that goes on. It needs Prepare like a new one, but never a command: its files
// come from an agent, and a command would start them with all rights of the person.
type Continued struct {
	Copy
	New   bool   // the earlier folder was gone, so this is another one from the same branch
	Moved bool   // someone changed the branch since the last run
	Aside string // the name that the earlier copy has now, if it was set aside
}

// Continue gives the copy of an earlier run to a new one. It starts from what is on the branch now. If
// it fails, the copy is as before. ErrNotSaved means that the earlier run has to be saved first.
func (c *Copies) Continue(ctx context.Context, further Further) (Continued, error) {
	if !ticketName.MatchString(further.Ticket) || !copyName.MatchString(further.Name) || further.Name[:strings.LastIndex(further.Name, "-")] != further.Ticket {
		return Continued{}, fmt.Errorf("%q isn't a copy for the ticket %q", further.Name, further.Ticket)
	}
	if further.Run < 1 || further.RunID == "" {
		return Continued{}, errors.New("a copy needs the number and the ID of its run")
	}
	r, err := c.open(ctx, further.Name, true)
	if err != nil {
		return Continued{}, err
	}
	defer func() { r.close() }()
	if r.Kept != "" { // we were killed while it got its other name
		if err := r.finishAside(); err != nil {
			return Continued{}, explain(err)
		}
		r.close()
		next, err := c.open(ctx, further.Name, true)
		if err != nil {
			return Continued{}, err
		}
		r = next
	}
	known := r.Name != ""
	if known && r.Project != tool.RealPath(further.Project) {
		return Continued{}, fmt.Errorf("the copy %s belongs to another folder, %s", r.Name, r.Project)
	}
	switch {
	case !known:
	case r.Stage == Made || r.Stage == Ready:
		return Continued{}, ErrNotSaved
	case r.Stage == Removing:
		return Continued{}, fmt.Errorf("the copy %s is being removed", r.Name)
	case r.Stage == Continuing:
		if err := r.settle(); err != nil {
			return Continued{}, explain(err)
		}
	}

	branch := "agent/" + further.Name
	found, err := r.look(Order{Project: further.Project, From: branch})
	var missing noBranch
	if errors.As(err, &missing) {
		return Continued{}, fmt.Errorf("%w: %s", ErrBranchGone, branch)
	}
	if err != nil {
		return Continued{}, explain(err)
	}
	if known && found.Common != r.Common {
		return Continued{}, fmt.Errorf("the project's Git data isn't at %s any more", r.Common)
	}
	folder := filepath.Join(c.runs, further.Name)
	if known {
		folder = r.Folder
	}
	if err := r.openElsewhere(found.Common, branch, folder); err != nil {
		return Continued{}, err
	}
	// A fresh folder still shows the changes from the ticket's first commit.
	found.PreparedPaths = r.PreparedPaths
	moved := known && r.saved() != found.Start

	_, err = os.Lstat(folder)
	if known && r.Stage == Saved && err == nil && further.Fresh {
		made, aside, err := r.replace(found, further)
		return Continued{Copy: made, New: true, Moved: moved, Aside: aside}, err
	}
	if known && r.Stage == Saved && err == nil {
		if err := r.goOn(found, further); err != nil {
			return Continued{}, err
		}
		return Continued{Copy: r.Copy, Moved: moved}, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Continued{}, err
	}
	made, err := r.makeAgain(found, further)
	return Continued{Copy: made, New: true, Moved: moved}, err
}

// saved is the commit that the last run left on the branch.
func (r *run) saved() string {
	if r.Result.Commit != "" {
		return r.Result.Commit
	}
	return r.Start
}

// goOn takes over the folder of the earlier run.
func (r *run) goOn(found record, further Further) error {
	if err := r.isOurs(); err != nil {
		return err
	}
	r.at("continue: list")
	r.Stage = Continuing
	if err := r.write(); err != nil {
		return explain(err)
	}
	if err := r.takeOver(found, further); err != nil {
		// The person may have pressed Ctrl+C. Putting everything back must still work.
		r.ctx = context.WithoutCancel(r.ctx)
		return errors.Join(explain(err), r.settle())
	}
	return nil
}

// untouched takes Git away from the copy, and makes sure that everything there is as a commit left it. next is
// the record for the next run so far.
func (r *run) untouched(found record) (next record, builds []string, err error) {
	r.at("continue: hide Git's data")
	pointer := filepath.Join(r.Folder, ".git")
	if _, err := os.Lstat(pointer); err == nil {
		if !r.isOwnGitFile() {
			return next, nil, fmt.Errorf("%w: the .git in %s isn't the one that we made", ErrUnsaved, r.Folder)
		}
		if err := os.Remove(pointer); err != nil {
			return next, nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return next, nil, err
	}
	r.at("continue: check")
	if now, err := r.hash(r.Common, "refs/heads/"+r.Branch); err != nil {
		return next, nil, err
	} else if now != found.Start {
		return next, nil, ErrBusy // someone made a commit just now
	}
	if err := r.checkGitState(found.Start); err != nil {
		return next, nil, err
	}
	next = r.record
	next.Settings, next.Author, next.Email, next.Large = found.Settings, found.Author, found.Email, found.Large
	next.Closed = next.closed(r.runs)
	r.Settings = next.Settings // these decide how files are compared
	files, builds, err := r.unsaved(found.Start)
	if err != nil {
		return next, nil, err
	}
	if len(files) > 0 {
		return next, nil, fmt.Errorf("%w. Commit or remove it in %s, then try again: %s", ErrUnsaved, r.Folder, someNames(files))
	}
	return next, builds, nil
}

func (r *run) takeOver(found record, further Further) error {
	next, builds, err := r.untouched(found)
	if err != nil {
		return err
	}
	if next.KeepOut, err = r.keepOut(r.Result.LeftOut, found.Start); err != nil {
		return err
	}
	if next.KeepSecret, err = r.keepOut(r.Result.Secret, found.Start); err != nil {
		return err
	}
	r.at("continue: note a person's files")
	if err := r.markPersons(builds); err != nil {
		return err
	}
	r.at("continue: temporary folder")
	if err := r.renewTemp(); err != nil {
		return err
	}
	next.TempMade = r.TempMade
	r.at("continue: index")
	if err := os.Rename(filepath.Join(r.shadow(), "check"), filepath.Join(r.shadow(), "index")); err != nil {
		return err
	}
	r.at("continue: take over")
	next.Run, next.RunID, next.Start, next.Stage = further.Run, further.RunID, found.Start, Made
	next.Runs = addRun(r.Runs, further.RunID)
	next.Began = r.First // people decide about all of the ticket's work, and not only about the last run's
	if further.Run == r.Run {
		next.Began = r.Began
	}
	next.Result, next.MayGo, next.GoesOn, next.Uncommitted, next.MissingLarge = Result{}, false, true, false, nil
	before := r.record
	r.record = next
	if err := r.write(); err != nil {
		r.record = before
		return err
	}
	r.at("continue: done")
	return nil
}

// Settle puts a copy back to how it was before a Continue that was killed. It changes no work.
func (c *Copies) Settle(ctx context.Context, name string) error {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return err
	}
	defer r.close()
	if r.Stage != Continuing {
		return nil
	}
	return explain(r.settle())
}

func (r *run) settle() error {
	// If a person has moved or deleted the folder, there is nothing to put back.
	if err := r.isOurs(); err == nil {
		pointer := filepath.Join(r.Folder, ".git")
		if _, err := os.Lstat(pointer); errors.Is(err, fs.ErrNotExist) && r.gitFile() != "" {
			// Not showGit: the person's own index stays as it is.
			if err := replaceFile(pointer, []byte(r.gitFile()), 0o644); err != nil {
				return err
			}
		}
	}
	r.at("continue: put back")
	r.Stage = Saved
	return r.write()
}

// makeAgain makes a new folder from the branch, because the earlier one is gone.
func (r *run) makeAgain(found record, further Further) (Copy, error) {
	first, from := r.First, r.From
	session, runs := r.Session, r.Runs
	if further.Fresh {
		session, runs = Session{}, nil
	}
	if r.Name != "" && further.Run == r.Run {
		found.Began = r.Began
	}
	if r.Name != "" {
		if r.Stage == Saved {
			if err := r.checkNote(found.Start); err != nil {
				return Copy{}, explain(err)
			}
		}
		if err := r.clear(""); err != nil {
			return Copy{}, explain(err)
		}
	} else {
		from = further.From
		first = r.whereItBegan(found, from)
		// RemoveOld leaves Git's note about a folder that isn't there, and that would be in the way now.
		r.Common, r.Folder = found.Common, filepath.Join(r.runs, further.Name)
		if _, err := os.Lstat(r.Folder); errors.Is(err, fs.ErrNotExist) {
			if err := r.checkNote(found.Start); err != nil {
				return Copy{}, explain(err)
			}
			if err := r.forgetWorktree(); err != nil {
				return Copy{}, explain(err)
			}
		}
	}
	if found.Began == "" {
		found.Began = first
	}
	found.First, found.From, found.Session, found.Runs, found.Uncommitted, found.again = first, from, session, runs, false, true
	return r.create(found, further.Name, further.Ticket, further.Run, further.RunID, []string{found.Start})
}

// checkNote refuses if Git's note about a folder that isn't there holds work. Maybe a person only moved the
// folder. Its files stay, but what they added for the next commit, and a commit on no branch, are only there.
func (r *run) checkNote(tip string) error {
	admin := r.admin()
	if admin == "" {
		return nil
	}
	if err := r.checkHead(admin); errors.Is(err, ErrOnNoBranch) {
		return fmt.Errorf("%w. The folder %s isn't there, but a commit was made there without a branch. If you moved it, move it back and make a branch for the commit. Then try again", ErrUnsaved, r.Folder)
	} else if err != nil {
		return err
	}
	names, err := r.staged(admin, tip)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("%w. The folder %s isn't there, but files were added there for the next commit. If you moved it, move it back and commit them. If you don't need them, let Git forget the folder with \"git worktree prune\". Then try again: %s", ErrUnsaved, r.Folder, someNames(names))
	}
	return nil
}

// whereItBegan finds the commit where the ticket's first run began, if the list doesn't know it any more.
func (r *run) whereItBegan(found record, from string) string {
	at := "HEAD"
	if from != "" {
		at = "refs/heads/" + from
	}
	out, err := r.inRepository(found.Common, nil, "merge-base", at, found.Start)
	if base := strings.TrimSpace(string(out)); err == nil && base != "" {
		return base
	}
	return found.Start
}

// openElsewhere refuses if a person has the branch open in another folder, for example to look at the
// work. A new commit there would change what they see under their feet.
func (r *run) openElsewhere(common, branch, own string) error {
	out, err := r.inRepository(common, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	folder := ""
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSuffix(line, "\n")
		if path, is := strings.CutPrefix(line, "worktree "); is {
			folder = path
		}
		if line == "branch refs/heads/"+branch && folder != own {
			return fmt.Errorf("%w: the branch %s is open in %s. Open another branch there, then try again", ErrUnsaved, branch, folder)
		}
	}
	return nil
}

// checkGitState refuses if the person is in the middle of something in the copy.
func (r *run) checkGitState(tip string) error {
	admin := r.admin()
	if admin == "" {
		return nil // they made Git forget the copy. Only its files count
	}
	there := func(name string) bool { _, err := os.Lstat(filepath.Join(admin, name)); return err == nil }
	if there("index.lock") || there("HEAD.lock") {
		return ErrBusy
	}
	if slices.ContainsFunc([]string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_LOG", "rebase-merge", "rebase-apply", "sequencer"}, there) {
		return fmt.Errorf("%w: a merge, a rebase or something like it isn't finished in %s", ErrUnsaved, r.Folder)
	}
	head, err := r.inRepository(admin, nil, "symbolic-ref", "--quiet", "HEAD")
	var failed *gitError
	if err != nil && !errors.As(err, &failed) {
		return err
	}
	if strings.TrimSpace(string(head)) != "refs/heads/"+r.Branch {
		return fmt.Errorf("%w: another branch is open in %s. Open %s there, then try again", ErrUnsaved, r.Folder, r.Branch)
	}
	names, err := r.staged(admin, tip)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return fmt.Errorf("%w. Commit or remove it in %s, then try again: %s", ErrUnsaved, r.Folder, someNames(names))
	}
	return nil
}

// staged returns what was added for the next commit. That may be nowhere else, not even in the files.
func (r *run) staged(admin, tip string) ([]string, error) {
	if _, err := os.Lstat(filepath.Join(admin, "index")); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	out, err := r.inRepository(admin, nil, "diff-index", "--cached", "-z", "--name-only", "--no-renames", "--no-ext-diff", tip)
	return fields(out), err
}

// unsaved returns the files that aren't as in the commit at the end of the branch, and those that are
// new or changed since Save although Git ignores them. builds are those of the latter that don't stop
// a run. Afterwards, the index check fits that commit.
func (r *run) unsaved(tip string) (changed, builds []string, err error) {
	before, err := r.filesOf(r.Common, tip)
	if err != nil {
		return nil, nil, err
	}
	if _, err := r.withIndex("check", nil, "read-tree", tip); err != nil {
		return nil, nil, err
	}
	notInCommit, err := r.notInCommit(tip)
	if err != nil {
		return nil, nil, err
	}
	now, err := r.tree("check", before, notInCommit)
	if err != nil {
		return nil, nil, err
	}
	if changed, _, err = r.inNoCommit(notInCommit); err != nil {
		return nil, nil, err
	}
	if changed, builds, err = r.withoutBuilds(changed); err != nil {
		return nil, nil, err
	}
	out, err := r.inCopy(nil, "diff-tree", "-r", "-z", "--name-only", "--no-renames", "--no-ext-diff", tip, now)
	if err != nil {
		return nil, nil, err
	}
	changed = append(changed, fields(out)...)
	slices.Sort(changed)
	return slices.Compact(changed), builds, nil
}

// buildFolders are for programs, not for people.
var buildFolders = []string{
	"node_modules", "bower_components", "vendor", "dist", "build", "out", "target", "bin", "obj", "coverage", ".next", ".nuxt", ".svelte-kit",
	".turbo", ".cache", ".parcel-cache", ".vite", ".venv", "venv", "__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox",
	".gradle", ".build", "DerivedData", "Pods",
}

// withoutBuilds takes out what changed in ignored build folders that the earlier run already had, such
// as node_modules. A person who tries the work changes files there all the time. Git data in there still
// counts, because Save would delete it.
func (r *run) withoutBuilds(changed []string) (left, taken []string, err error) {
	if len(changed) == 0 {
		return nil, nil, nil
	}
	out, err := r.withIndex("check", nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, nil, err
	}
	noted, err := r.notedFiles()
	if err != nil {
		return nil, nil, err
	}
	var builds []string
	for _, folder := range fields(out) {
		if !strings.HasSuffix(folder, "/") || !slices.Contains(buildFolders, filepath.Base(folder)) {
			continue
		}
		for name := range noted {
			if strings.HasPrefix(name, folder) {
				builds = append(builds, folder)
				break
			}
		}
	}
	for _, name := range changed {
		parts := strings.Split(name, "/")
		gits := slices.ContainsFunc(parts, isGitName) || strings.EqualFold(parts[len(parts)-1], "HEAD")
		if !gits && slices.ContainsFunc(builds, func(folder string) bool { return strings.HasPrefix(name, folder) }) {
			taken = append(taken, name)
		} else {
			left = append(left, name)
		}
	}
	return left, taken, nil
}

// keepOut returns those of the files that the earlier run left out of its commit that still belong there.
// Prepare gives the copy its own version of them, and then nobody could tell any more. One that a person
// has committed since isn't private.
func (r *run) keepOut(leftOut []string, tip string) ([]string, error) {
	if len(leftOut) == 0 {
		return nil, nil
	}
	now, err := r.filesOf(r.Common, tip)
	if err != nil {
		return nil, err
	}
	earlier, err := r.filesOf(r.Common, r.saved())
	if err != nil {
		return leftOut, nil // a person removed that commit
	}
	return slices.DeleteFunc(slices.Clone(leftOut), func(name string) bool { return now[name] != earlier[name] }), nil
}

// renewTemp makes the temporary folder again if someone deleted it.
func (r *run) renewTemp() error {
	if r.TempMade.Number != 0 {
		err := isFolder(r.Temp, r.TempMade)
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		r.TempMade = identityMark{}
		if err := r.write(); err != nil {
			return err
		}
	}
	syscall.Rmdir(r.Temp) // only an empty one, from a try that was killed
	var err error
	r.TempMade, err = makeFolder(r.Temp)
	return errors.Join(err, r.write())
}

func someNames(names []string) string {
	const most = 10
	var text strings.Builder
	for i, name := range names[:min(len(names), most)] {
		if i > 0 {
			text.WriteString(", ")
		}
		fmt.Fprintf(&text, "%q", name)
	}
	if more := len(names) - most; more > 0 {
		fmt.Fprintf(&text, " and %d more", more)
	}
	return text.String()
}

// Remember notes what the run's tool needs for going on later.
func (c *Copies) Remember(ctx context.Context, name string, session Session) error {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return err
	}
	defer r.close()
	r.Session = session
	return explain(r.write())
}

// Session is what we remember about the tool's own memory of its work. ID is empty if it has none.
type Session struct {
	ID    string
	Spent float64 // in US$, for all runs that used it. Negative if nobody knows
	Tool  string  `json:",omitempty"` // whose session it is. Empty from before there were others, for Claude Code
	// Used is for a tool that counts the earlier runs of its session too. Missing if nobody knows.
	Used *tool.Tokens `json:",omitempty"`
}

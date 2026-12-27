// Package copies gives each run a copy of a project: a Git worktree on a branch of its own. At the
// end it saves all changes there as one commit, and later it removes the copy and keeps the branch.
//
// The order is Make, Prepare, then the agent's work, Save, Remove. Each of them can be repeated
// after a crash. The caller must make sure that nothing of the agent runs any more before Save.
//
// Three things hold at any time. The person's own folder, branch and index never change. Only what
// is on our own list is deleted. And no file in a copy decides what Git starts: all work on a copy
// uses a small folder of our own as Git's folder, so nobody's Git settings are read there.
package copies

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"workbench/internal/runner/tool"
)

var (
	// ErrMayWork means that nobody proved that every program of the run has ended. Nothing was touched.
	ErrMayWork = errors.New("programs of this run may still work, so its copy can't be saved yet")
	// ErrBusy means that something else works on this run, maybe a Git that a killed runner left
	// behind. It ends by itself, so try again a little later.
	ErrBusy = errors.New("something else is still working on this copy. Try again in a moment")
	// ErrNotSaved means that Remove would lose the agent's work.
	ErrNotSaved = errors.New("the changes in this copy aren't saved yet")
	// ErrChanged means that Remove would lose what a person changed there after the run.
	ErrChanged = errors.New("someone changed files in this copy after the run. Commit them there, or confirm that they can be deleted")
	// ErrDiskFull means that nothing is lost, but there must be more room first.
	ErrDiskFull = errors.New("the disk is full. Make some room and try again")
)

// Stage says how far a copy is.
type Stage string

const (
	Making   Stage = "making" // Make didn't finish. Make it again, or remove it
	Made     Stage = "made"   // nothing may work there before Prepare
	Ready    Stage = "ready"
	Saved    Stage = "saved"
	Removing Stage = "removing"
	// Continuing means that Continue didn't finish. The copy still belongs to the earlier run. Settle it
	Continuing Stage = "continuing"
)

// Order says what to copy.
type Order struct {
	Project string // the approved folder, with its full path
	From    string // the branch to start from. Empty means the one that is open in the project now
	Ticket  string // such as APP-12
	Run     int    // 1 for the first run of the ticket
	RunID   string // the name under which its programs are started. Save needs proof about exactly this one
}

// Copy is one copy on our list.
type Copy struct {
	Name    string // such as APP-12-1
	Ticket  string
	Run     int
	RunID   string
	Project string
	Common  string // the project's Git data, which may lie elsewhere. The agent must not reach it
	From    string
	Start   string // the commit it started from. In a follow-up run, where that one went on
	// Began is where the run started before its first stretch. Start moves on with each stretch.
	Began  string
	First  string // the commit where the ticket's first run in this copy started
	Folder string
	// Temp is an empty folder beside the copy, for this run only. It goes away with the copy.
	Temp string
	// Closed are folders that the agent must neither read nor write: the project, its Git data and
	// all copies. Only this copy's own Folder and Temp are open. No link is part of any of these paths.
	Closed []string
	Branch string
	Stage  Stage
	// Uncommitted means that the project had changes that weren't committed. The copy lacks them.
	Uncommitted bool
	// MissingLarge names files of Git LFS that this computer never downloaded. The copy has only
	// their pointers.
	MissingLarge []string
	// PreparedPaths marks paths changed by the owner's command before the agent started.
	PreparedPaths map[string]bool `json:",omitempty"`
	Result        Result
	Session       Session // see Remember
	// Runs are all runs whose files may still be in the folder, or whose words in the agent's memory.
	Runs []string
	// Kept is the copy's other name once no run goes on there any more, see keep.go.
	Kept string
}

// Result is what a run left behind. The agent chose the names, so make them safe before showing them.
type Result struct {
	Commit  string   // empty if nothing changed
	Files   []string // changed, new and deleted ones, in all stretches of the run together
	Removed []string // Git data that appeared in the copy
	// Hidden are new files that aren't in the commit, because only the agent's own ignore rules hide
	// them. They are deleted with the copy. It names the first 100, and HiddenCount counts all.
	Hidden      []string
	HiddenCount int
	// Hooks are changed files that the person's Git would start in this copy, because their settings
	// name files of the project as hooks, or for comparing, filtering or merging. Tell them before
	// they use Git here.
	Hooks []string
	// Unclear are such settings that we can't follow, for example because they first go to another
	// folder. What they start may have changed too. Say that plainly.
	Unclear []string
	LeftOut []string // files that also have a name outside the copy, so they may be private, and folders that are too deep
	// Secret are files that hold a value that must stay on this computer, such as the person's API key. They
	// aren't in the commit either, only in the copy, and Remove asks before it deletes them.
	Secret []string
}

// Copies makes and removes copies. Several programs may use the same folders at once.
type Copies struct {
	runs string       // the folder that holds the copies
	list string       // our own list, one folder for each copy
	git  string       // the program
	env  []string     // the person's own variables. A later one wins
	at   func(string) // for tests: called before each step
}

// New needs the folder for the copies, where a person can look into them, and the runner's settings
// folder for the list. No agent may write in the settings folder.
func New(runs, settings string) (*Copies, error) {
	if !supported {
		return nil, errors.New("runs don't work on this system yet")
	}
	if !filepath.IsAbs(runs) || !filepath.IsAbs(settings) {
		return nil, errors.New("the folders for runs need their full path")
	}
	return &Copies{runs: tool.RealPath(runs), list: filepath.Join(tool.RealPath(settings), "copies"), git: "git", env: os.Environ(), at: func(string) {}}, nil
}

const (
	tempEnd    = "-temp"
	lockReason = "an agent works here"
)

var ticketName = regexp.MustCompile(`^[A-Z]{2,6}-[1-9][0-9]{0,8}$`)

// errTaken means that an earlier run has this name, so another one can still be free.
var errTaken = errors.New("another run has this name")

// Make makes the branch and the copy. If it fails, nothing is left behind. After a Make that was
// killed, it begins again. If a person put something into that folder, it returns a ChangedError.
// Its name has the run's number, or the next one that is free: whoever goes back to a backup starts runs with the same
// numbers once more, and the work of the earlier ones stays.
func (c *Copies) Make(ctx context.Context, order Order) (Copy, error) {
	// The name becomes a part of paths and of a branch, so nothing unexpected may get through.
	if !ticketName.MatchString(order.Ticket) {
		return Copy{}, fmt.Errorf("%q isn't a ticket's number", order.Ticket)
	}
	if order.Run < 1 {
		return Copy{}, fmt.Errorf("%d isn't a run's number", order.Run)
	}
	if order.RunID == "" {
		return Copy{}, errors.New("a copy needs the ID of its run")
	}
	var plan makePlan
	for number := order.Run; ; number++ {
		name := order.Ticket + "-" + strconv.Itoa(number)
		if plan.tips[name] != "" {
			// A record may belong to an interrupted Make. Check it under its lock.
			if _, err := os.Lstat(c.recordPath(name)); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		made, err := c.makeNamed(ctx, name, order, &plan)
		if !errors.Is(err, errTaken) {
			return made, err
		}
	}
}

// Check the project once even when earlier runs have taken many names.
// create checks the chosen branch again before using it.
type makePlan struct {
	found record
	tips  map[string]string
	off   map[string][][2]string
}

func (c *Copies) makeNamed(ctx context.Context, name string, order Order, plan *makePlan) (Copy, error) {
	r, err := c.open(ctx, name, true)
	if err != nil {
		return Copy{}, err
	}
	defer r.close()
	var earlier []string // where a killed try may have left our branch
	if r.Name != "" {
		// A follow-up run that was killed while its folder was made again is Making too, and its branch holds work.
		if (r.Stage != Making || r.Before != "") && r.RunID != order.RunID && !slices.Contains(r.Runs, order.RunID) {
			return Copy{}, errTaken
		}
		if r.Stage != Making {
			return Copy{}, fmt.Errorf("%s already has a copy", name)
		}
		earlier = []string{r.Start, r.Before}
		if err := r.clear(""); err != nil {
			return Copy{}, explain(err)
		}
	}
	if plan.tips == nil {
		plan.found, err = r.look(order)
		if err != nil {
			return Copy{}, explain(err)
		}
		plan.found.First = plan.found.Start
		plan.off = r.off
		out, err := r.inRepository(plan.found.Common, nil, "for-each-ref", "--format=%(refname:strip=3) %(objectname)", "refs/heads/agent/"+order.Ticket+"-*")
		if err != nil {
			return Copy{}, err
		}
		plan.tips = map[string]string{}
		for line := range strings.Lines(string(out)) {
			branch, hash, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
			plan.tips[branch] = hash
		}
	}
	if tip := plan.tips[name]; tip != "" && !slices.Contains(earlier, tip) {
		return Copy{}, errTaken
	}
	r.off = plan.off
	return r.create(plan.found, name, order.Ticket, order.Run, order.RunID, earlier)
}

func addRun(all []string, id string) []string {
	if slices.Contains(all, id) {
		return all
	}
	return append(slices.Clone(all), id)
}

// create makes the folder, and the branch if it isn't there. mine are the commits at which an existing
// branch is ours.
func (r *run) create(found record, name, ticket string, number int, id string, mine []string) (Copy, error) {
	found.Copy = Copy{
		Name: name, Ticket: ticket, Run: number, RunID: id, Project: found.Project, Common: found.Common, From: found.From, Start: found.Start, Began: cmp.Or(found.Began, found.Start), First: found.First,
		Folder: filepath.Join(r.runs, name), Branch: "agent/" + name, Stage: Making, Uncommitted: found.Uncommitted, Session: found.Session,
		Runs: addRun(found.Runs, id), PreparedPaths: found.PreparedPaths,
	}
	found.Temp = found.Folder + tempEnd
	found.Closed = found.closed(r.runs)
	var err error
	if found.Before, err = r.hash(found.Common, "refs/heads/"+found.Branch); err != nil {
		return Copy{}, err
	}
	if found.Before != "" && !slices.Contains(mine, found.Before) {
		return Copy{}, fmt.Errorf("the project already has a branch named %s", found.Branch)
	}
	if inTheWay, err := r.hash(found.Common, "refs/heads/agent"); err != nil {
		return Copy{}, err
	} else if inTheWay != "" {
		return Copy{}, fmt.Errorf("the project has a branch named agent, so Git can't make %s. Rename that branch", found.Branch)
	}
	for _, folder := range []string{found.Folder, found.Temp} {
		if _, err := os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
			return Copy{}, fmt.Errorf("there is already something at %s, and we didn't make it", folder)
		}
	}
	r.record = found
	if err := r.build(); err != nil {
		// The person may have pressed Ctrl+C. Clearing up must still work.
		r.ctx = context.WithoutCancel(r.ctx)
		return Copy{}, errors.Join(explain(err), r.giveUp())
	}
	return r.Copy, nil
}

// build does the work of Make. The list is written first, so a crash never leaves something that
// nobody knows about.
func (r *run) build() error {
	r.at("make: list")
	if err := r.write(); err != nil {
		return err
	}
	r.at("make: folder")
	if err := os.MkdirAll(r.runs, 0o700); err != nil {
		return err
	}
	var err error
	if r.Made, err = makeFolder(r.Folder); err != nil {
		return err
	}
	r.at("make: temporary folder")
	if r.TempMade, err = makeFolder(r.Temp); err != nil {
		return err
	}
	r.at("make: note the folders")
	if err := r.write(); err != nil {
		return err
	}
	r.at("make: our own Git folder")
	if err := r.makeShadow(); err != nil {
		return err
	}
	r.at("make: branch")
	if err := r.moveBranch(r.Start, r.Before); err != nil {
		return err
	}
	r.madeBranch = r.Before == ""
	r.at("make: worktree")
	// The lock keeps "git worktree prune" away, because the copy has no .git until it is saved.
	if err := r.changeWorktrees("add", "--quiet", "--no-checkout", "--lock", "--reason", lockReason, r.Folder, r.Branch); err != nil {
		return err
	}
	if r.again {
		if err := r.renameAdmin(); err != nil {
			return err
		}
	}
	r.at("make: hide Git's data")
	if err := os.Remove(filepath.Join(r.Folder, ".git")); err != nil {
		return err
	}
	r.at("make: files")
	if _, err := r.inCopy(nil, "read-tree", r.Start); err != nil {
		return err
	}
	_, err = r.inCopy(nil, "checkout-index", "--all", "--index")
	out, listErr := r.inCopy(nil, "ls-files", "-z")
	if listErr != nil {
		return listErr
	}
	names := fields(out)
	if clash := r.checkCapitals(names); clash != nil {
		return clash // clearer than what Git says about it
	}
	if err != nil {
		return err
	}
	r.at("make: ignore rules")
	if err := r.firstRules(names); err != nil {
		return err
	}
	r.at("make: large files")
	if err := r.fillLarge(); err != nil {
		return err
	}
	r.at("make: hooks")
	if r.Hooks, err = r.firstHooks(); err != nil {
		return err
	}
	r.at("make: done")
	r.Stage = Made
	return r.write()
}

// identityMark tells our folder from another one at the same place.
type identityMark struct {
	Number uint64 // 0 if we didn't make it, or didn't get to note it
	Born   int64  // when it was made, or 0 if the system doesn't say
}

func markOf(path string) (identityMark, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return identityMark{}, err
	}
	return identityMark{inode(info), born(path)}, nil
}

func makeFolder(path string) (identityMark, error) {
	if err := os.Mkdir(path, 0o700); err != nil {
		return identityMark{}, err
	}
	made, err := markOf(path)
	if err != nil {
		syscall.Rmdir(path)
	}
	return made, err
}

// giveUp takes back a Make that failed. Here we know that the branch is ours and still empty. After
// a crash we can't be sure, so then it stays.
func (r *run) giveUp() error {
	r.live = true
	if err := r.clear(""); err != nil {
		return err
	}
	if r.madeBranch {
		if _, err := r.inProject(nil, "update-ref", "-d", "refs/heads/"+r.Branch, r.Start); err != nil {
			return err
		}
	}
	return r.drop()
}

// clear removes everything of a copy but its place on the list and its branch. seen is as in
// RemoveAnyway.
func (r *run) clear(seen string) error {
	if err := r.checkFolders(); err != nil {
		return err
	}
	if err := r.deleteCopy(seen); err != nil {
		return err
	}
	r.at("clear: temporary folder")
	if err := r.deleteFolder(r.Temp, r.TempMade); err != nil {
		return err
	}
	r.at("clear: skills")
	if err := r.deleteFolder(r.skills(), r.SkillsMade); err != nil {
		return err
	}
	r.at("clear: worktree")
	if err := r.forgetWorktree(); err != nil {
		return err
	}
	r.at("clear: our own Git folder")
	return errors.Join(wipe(r.shadow()), wipe(r.rulesFolder()), wipe(r.notesPath()))
}

// Remove deletes a copy that is saved, and keeps its branch. It also clears up after a Make that
// was killed. If something changed there after Save, it returns a ChangedError and deletes nothing.
// The temporary folder goes away without a check.
func (c *Copies) Remove(ctx context.Context, name string) error {
	return c.remove(ctx, name, "")
}

// RemoveAnyway deletes a copy although something there is on no branch. Only a person may decide
// that, after they saw what a ChangedError names. seen comes from that error. If something else
// changed since then, there is a new one, and nothing is deleted.
func (c *Copies) RemoveAnyway(ctx context.Context, name, seen string) error {
	return c.remove(ctx, name, seen)
}

func (c *Copies) remove(ctx context.Context, name, seen string) error {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return err
	}
	defer r.close()
	return r.remove(seen)
}

func (r *run) remove(seen string) error {
	if err := r.checkFolders(); err != nil {
		return err
	}
	if r.Stage == Made || r.Stage == Ready {
		_, err := os.Lstat(r.Folder)
		gone := errors.Is(err, os.ErrNotExist)
		if !gone && !r.ended {
			return ErrNotSaved
		}
		if away := (&ChangedError{Seen: "away", Away: r.Folder}); gone && seen != away.Seen {
			return away
		}
	}
	if r.Stage != Making {
		r.at("remove: list")
		if r.Stage != Removing {
			r.Was = r.Stage
		}
		r.Stage = Removing
		if err := r.write(); err != nil {
			return explain(err)
		}
	}
	if err := r.clear(seen); err != nil {
		return explain(err)
	}
	return r.drop()
}

// asidePath is where the copy's folder is while we check and delete it, such as APP_12_1 for APP-12-1. No
// copy has such a name. It's exactly as long, because the length of a path decides how deep we can look.
// Otherwise a very deep folder would seem to have changed.
func (r *run) asidePath() string {
	return filepath.Join(filepath.Dir(r.Folder), strings.ReplaceAll(filepath.Base(r.Folder), "-", "_"))
}

// here is where the copy's folder is now.
func (r *run) here() string {
	if r.aside {
		return r.asidePath()
	}
	return r.Folder
}

// deleteCopy deletes the copy's folder, but nothing of a person without their yes. It moves the folder
// away first. Otherwise an editor could still save there between the check and the deletion.
func (r *run) deleteCopy(seen string) error {
	if r.live || r.Made.Number == 0 {
		return r.deleteFolder(r.Folder, r.Made)
	}
	r.at("remove: move")
	err := isFolder(r.asidePath(), r.Made)
	if errors.Is(err, os.ErrNotExist) {
		if err = isFolder(r.Folder, r.Made); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err == nil {
			err = os.Rename(r.Folder, r.asidePath())
		}
	}
	if err != nil {
		return err
	}
	r.aside = true
	r.at("remove: check")
	if err := r.checkLoss(seen); err != nil {
		return errors.Join(err, r.moveBack())
	}
	r.at("remove: delete")
	err = wipe(r.here())
	r.aside = err != nil
	return err
}

// moveBack puts the copy's folder where a person looks for it.
func (r *run) moveBack() error {
	if _, err := os.Lstat(r.Folder); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("something new is at %s, so the copy is now at %s", r.Folder, r.asidePath())
	}
	if err := os.Rename(r.asidePath(), r.Folder); err != nil {
		return err
	}
	r.aside = false
	if r.Stage == Removing && !r.MayGo {
		r.Stage = cmp.Or(r.Was, Saved)
	}
	return r.write()
}

// isOurs makes sure that nobody put another folder in the place of the copy.
func (r *run) isOurs() error { return isFolder(r.Folder, r.Made) }

// checkFolders does the same for all our folders before we delete them. One that is gone is fine, and
// so is one that we never noted. But if the folder around them is gone, they are only somewhere else.
func (r *run) checkFolders() error {
	if _, err := os.Stat(filepath.Dir(r.Folder)); r.Made.Number != 0 && err != nil {
		return fmt.Errorf("the folder with the copies isn't there. If it's on another disk, connect it and try again: %w", err)
	}
	for path, made := range map[string]identityMark{r.Folder: r.Made, r.Temp: r.TempMade, r.skills(): r.SkillsMade} {
		if err := isFolder(path, made); made.Number != 0 && err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func isFolder(path string, made identityMark) error {
	now, err := markOf(path)
	if err != nil {
		return err
	}
	if now.Number == 0 || now != made {
		return fmt.Errorf("%s isn't the folder that we made, so it stays as it is", path)
	}
	return nil
}

func (r *run) deleteFolder(path string, made identityMark) error {
	if made.Number == 0 {
		// We were killed around making it. If it's ours, it's empty. This removes only an empty folder,
		// never a file. In a Make that just failed, we know that it isn't ours.
		if !r.live {
			syscall.Rmdir(path)
		}
		return nil
	}
	if err := isFolder(path, made); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return wipe(path)
}

// admin finds the folder in which Git keeps its notes about our copy. It is empty if there is none.
func (r *run) admin() string {
	notes, _ := filepath.Glob(filepath.Join(quoteGlob(r.Common), "worktrees", "*", "gitdir"))
	for _, note := range notes {
		if text, err := os.ReadFile(note); err == nil && strings.TrimSuffix(string(text), "\n") == filepath.Join(r.Folder, ".git") {
			return filepath.Dir(note)
		}
	}
	return ""
}

// renameAdmin gives the copy a name of its own in Git's list. If a person moved the earlier folder, that
// one still points to the earlier name, and a commit there must not end up on the agent's branch.
func (r *run) renameAdmin() error {
	unlock, err := r.lockWorktrees()
	if err != nil {
		return err
	}
	defer unlock()
	admin := r.admin()
	if admin == "" {
		return errors.New("Git didn't note the new folder")
	}
	return os.Rename(admin, filepath.Join(filepath.Dir(admin), r.Name+"-"+strings.ToLower(rand.Text()[:8])))
}

func quoteGlob(path string) string {
	return regexp.MustCompile(`[\\*?\[]`).ReplaceAllString(path, `\$0`)
}

// forgetWorktree makes Git forget the copy, whose folder is already gone. "git worktree prune" would
// also forget the person's own copies, for example those on a disk that isn't connected.
func (r *run) forgetWorktree() error {
	admin := r.admin()
	if admin == "" {
		return nil
	}
	if r.unasked && !r.MayGo {
		// We didn't delete the folder. If a person moved it, Git still needs its note to work there. Without our
		// lock, Git forgets a folder that is really gone by itself.
		if reason, err := os.ReadFile(filepath.Join(admin, "locked")); err != nil || strings.TrimSpace(string(reason)) != lockReason {
			return nil
		}
		return r.changeWorktrees("unlock", r.Folder)
	}
	return r.changeWorktrees("remove", "--force", "--force", r.Folder)
}

// changeWorktrees lets only one run at a time change the project's list of worktrees. Git stumbles
// over notes that another Git has only half written.
func (r *run) changeWorktrees(args ...string) error {
	unlock, err := r.lockWorktrees()
	if err != nil {
		return err
	}
	defer unlock()
	// Keep the spelling of the copy's path in Git's worktree records on macOS.
	_, err = r.inProject(nil, append([]string{"-c", "core.precomposeUnicode=false", "worktree"}, args...)...)
	return err
}

func (r *run) lockWorktrees() (unlock func(), err error) {
	// The lock is on the folder itself, so it leaves nothing behind there.
	folder, err := os.Open(r.Common)
	if err != nil {
		return nil, err
	}
	for {
		err := lockFile(folder)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrBusy) {
			folder.Close()
			return nil, err
		}
		select {
		case <-r.ctx.Done():
			folder.Close()
			return nil, r.ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	r.holds = folder
	return func() {
		r.holds = nil
		unlockFile(folder)
		folder.Close()
	}, nil
}

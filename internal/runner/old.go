package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/visible"
)

const (
	keepCopies = 7 * 24 * time.Hour
	lookForOld = time.Hour
)

// remover removes copies whose ticket has been done for 7 days. The server knows the tickets. But what it says
// is never enough: this computer counts 7 days itself, and keeps everything that is on no branch.
type remover struct {
	desk   desk
	server server
	later  time.Time       // it looks again then
	stays  map[string]bool // copies that can't go, each with its run, until the next start of the runner
}

// remove removes at most one copy, because a large one takes a while. Call it when no agent works.
func (o *remover) remove(ctx context.Context) {
	if time.Now().Before(o.later) {
		return
	}
	o.later = time.Now().Add(lookForOld)
	list, _ := o.desk.copies.List() // keep reports a problem with the list when it matters
	kept, _ := o.desk.copies.ListKept()
	mine, ask := map[string][]copies.Copy{}, api.RunnerCopies{Runs: []string{}}
	for _, one := range slices.Concat(list, kept) {
		if run, _, ok := runOf(one.RunID); ok && one.Stage == copies.Saved && !o.stays[one.Entry()+one.RunID] {
			if mine[run] == nil {
				ask.Runs = append(ask.Runs, run)
			}
			mine[run] = append(mine[run], one)
		}
	}
	if len(mine) == 0 {
		return
	}
	var reply api.OldCopies
	if err := o.server.ask(ctx, "POST", "/api/v1/runner/copies", ask, http.StatusOK, &reply); err != nil {
		if ctx.Err() == nil && !isLost(err) {
			o.desk.say("Couldn't ask which copies are old: %s.\n", visible.Text(err.Error()))
		}
		return
	}
	for _, run := range reply.Runs {
		for _, one := range mine[run] {
			// Whoever takes back the approval of a folder doesn't want us to change anything there.
			if allowed, _ := o.desk.rights(one.Project, one.Ticket); !allowed {
				continue
			}
			err := o.desk.copies.RemoveOld(ctx, one.Entry(), one.RunID, time.Now().Add(-keepCopies))
			switch {
			case err == nil:
				o.desk.say("Removed the old copy %s, because its ticket has been finished for 7 days. The branch %s stays.\n", quoted(one.Entry()), one.Branch)
				o.later = time.Time{} // there may be more
				return
			case errors.Is(err, copies.ErrTooNew), errors.Is(err, copies.ErrBusy), errors.Is(err, copies.ErrNotSaved):
			case ctx.Err() != nil:
				return
			default:
				o.stays[one.Entry()+one.RunID] = true
				o.desk.say("The old copy %s stays: %s.\nIf you don't need it any more: %s copies --remove %s\n", quoted(one.Entry()), visible.Text(err.Error()), ProgramName(), one.Entry())
			}
		}
	}
}

// Copies shows the copies on this computer and how much room they use.
func (r *Runner) Copies() error {
	d, err := r.deskHere()
	if err != nil {
		return err
	}
	list, err := d.allCopies()
	if len(list) == 0 {
		if err == nil {
			r.say("There are no copies on this computer.\n")
		}
		return err
	}
	var all int64
	for _, one := range list {
		size := d.copies.Size(one)
		all += size
		r.say("%s, %s, %s\n    %s\n    %s\n", quoted(one.Entry()), quoted(filepath.Base(one.Project)), sizeText(size), one.Folder, stateOf(one))
	}
	r.say("Together they use %s. A copy is removed 7 days after its ticket is Done or Cancelled, and its branch stays.\n"+
		"A copy with work that is on no branch stays too. To remove one: %s copies --remove %s\n", sizeText(all), ProgramName(), list[0].Entry())
	return err
}

// RemoveCopy removes a copy that the person names. If something in there is on no branch, it first shows what,
// and needs a yes to exactly that.
func (r *Runner) RemoveCopy(ctx context.Context, name string) error {
	d, err := r.deskHere()
	if err != nil {
		return err
	}
	list, listed := d.allCopies()
	i := slices.IndexFunc(list, func(one copies.Copy) bool { return one.Entry() == name })
	if i < 0 {
		return errors.Join(fmt.Errorf("there is no copy %s. To see all: %s copies", quoted(name), ProgramName()), listed)
	}
	one := list[i]
	remove := func(seen string) error { return d.copies.RemoveAnyway(ctx, name, seen) }
	if one.Stage == copies.Made || one.Stage == copies.Ready {
		// The proof ends what is left of the run. So first, no other program of ours may be at work on it.
		if now, err := r.worksOn(); err != nil {
			return err
		} else if now == one.RunID {
			return fmt.Errorf("an agent works in the copy %s. Stop its run first", quoted(name))
		}
		remove = func(seen string) error {
			gone, err := d.ended(one)
			if err != nil {
				return err
			}
			return d.copies.RemoveUnsaved(ctx, name, seen, gone)
		}
	}
	err = remove("")
	if asks, ok := errors.AsType[*copies.ChangedError](err); ok {
		r.say("%s\n    %s\n", stateOf(one), one.Folder)
		if asks.Away != "" {
			r.say("This folder isn't there. If you only moved it, move it back.\n")
		} else {
			const shown = 20
			r.say("These files are on no branch, and would be gone for good:\n")
			for _, file := range asks.Files[:min(len(asks.Files), shown)] {
				r.say("    %s\n", visible.Written(file))
			}
			if more := asks.Count - shown; more > 0 {
				r.say("    and %d more\n", more)
			}
		}
		w := openWindow(r.in, r.out)
		if !w.isYes(ctx, "Remove the copy "+quoted(name)+"?") {
			if w.ended {
				return w.cancelled(ending{"refused", "nothing was removed"})
			}
			r.say("\n")
			return ending{"refused", "nothing was removed"}
		}
		if err = remove(asks.Seen); errors.As(err, &asks) {
			err = errors.New("something in the copy changed in the meantime, so nothing was removed. Try again")
		}
	}
	if err != nil {
		return err
	}
	if one.Stage == copies.Made || one.Stage == copies.Ready {
		d.clear(one.RunID)
	}
	d.tidyNotes(filepath.Join(r.store.folder, "sent"))
	d.memoryTidier()()
	r.say("Removed the copy %s. The branch %s stays.\n", quoted(name), one.Branch)
	return nil
}

// deskHere is the desk of a command in the terminal. It saves nothing, so it needs no key.
func (r *Runner) deskHere() (desk, error) {
	return r.desk(func(run string) string { return filepath.Join(r.store.folder, "runs", run) }, Key{})
}

func (d desk) allCopies() ([]copies.Copy, error) {
	list, err := d.copies.List()
	kept, err2 := d.copies.ListKept()
	return slices.Concat(list, kept), errors.Join(err, err2)
}

// worksOn is the run that perhaps works on this computer now, also in another program of ours.
func (r *Runner) worksOn() (string, error) {
	text, err := os.ReadFile(filepath.Join(r.store.folder, "work.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	var now memory
	if err == nil {
		err = json.Unmarshal(text, &now)
	}
	if err != nil || now.Run == "" {
		return "", err
	}
	return now.name(), nil
}

func stateOf(one copies.Copy) string {
	outside := len(one.Result.LeftOut) + len(one.Result.Secret) + one.Result.HiddenCount
	switch one.Stage {
	case copies.Saved:
		text := fmt.Sprintf("Its work is on the branch %s.", one.Branch)
		if outside > 0 {
			text = fmt.Sprintf("Its work is on the branch %s, but not %d of its files.", one.Branch, outside)
		}
		if one.Kept != "" {
			text += " The next run got a new copy, so nothing goes on here."
		}
		return text
	case copies.Removing:
		return "It's being removed."
	}
	return "An agent works here, or its work isn't saved yet."
}

// sizeText writes a size as "fileSize" on the page does (web/src/numbers.ts).
func sizeText(bytes int64) string {
	switch {
	case bytes == 1:
		return "1 byte"
	case bytes < 1000:
		return fmt.Sprintf("%d bytes", bytes)
	case bytes < 999_500:
		return fmt.Sprintf("%d kB", (bytes+500)/1000)
	case bytes < 999_950_000:
		tenths := (bytes + 50_000) / 100_000
		return fmt.Sprintf("%d.%d MB", tenths/10, tenths%10)
	}
	tenths := (bytes/10_000_000 + 5) / 10
	return fmt.Sprintf("%d.%d GB", tenths/10, tenths%10)
}

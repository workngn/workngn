package copies

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"workbench/internal/runner/process"
)

// Sometimes nobody may go on in a copy any more, although its branch goes on: an earlier run had secrets, and
// the program doesn't know them now, so it couldn't tell which files hold one. Then the copy gets another name,
// such as APP-12-1-old-1, and a new one takes its place. It stays until a person removes it, or until RemoveOld
// finds that nothing in it is only there.
//
// One single write of the list decides. After a crash before it, Settle puts everything back. After it, only
// names are left to change, and whoever sees the copy next does that.

var keptName = regexp.MustCompile(`^([A-Z]{2,6}-[1-9][0-9]{0,8}-[1-9][0-9]*)-old-[1-9][0-9]*$`)

// Entry is the copy's name on our list, and that of its folder.
func (c Copy) Entry() string { return cmp.Or(c.Kept, c.Name) }

// ListKept returns the copies in which no run goes on any more. List doesn't have them.
func (c *Copies) ListKept() ([]Copy, error) { return c.all(true) }

// setAside gives the copy its other name. It refuses like goOn if a person has work there that is in no commit,
// because the next run would miss it.
func (r *run) setAside(found record) error {
	if err := r.isOurs(); err != nil {
		return err
	}
	r.at("set aside: list")
	r.Stage = Continuing
	if err := r.write(); err != nil {
		return explain(err)
	}
	if err := r.decideAside(found); err != nil {
		r.ctx = context.WithoutCancel(r.ctx) // see goOn
		return errors.Join(explain(err), r.settle())
	}
	return explain(r.finishAside())
}

func (r *run) decideAside(found record) error {
	if _, _, err := r.untouched(found); err != nil {
		return err
	}
	r.at("set aside: temporary folder")
	if err := errors.Join(r.deleteFolder(r.Temp, r.TempMade), r.deleteFolder(r.skills(), r.SkillsMade)); err != nil {
		return err
	}
	next := r.record
	next.TempMade, next.SkillsMade = identityMark{}, identityMark{}
	for number := 1; ; number++ {
		next.Kept = fmt.Sprintf("%s-old-%d", r.Name, number)
		next.Folder = filepath.Join(filepath.Dir(r.Folder), next.Kept)
		free, then := true, &run{record: next}
		for _, path := range []string{next.Folder, then.asidePath(), then.skills(), next.Folder + tempEnd, r.place(next.Kept)} {
			_, err := os.Lstat(path)
			free = free && errors.Is(err, fs.ErrNotExist)
		}
		if free {
			break
		}
	}
	next.Temp, next.Stage = next.Folder+tempEnd, Saved
	r.at("set aside: decide")
	before := r.record
	r.record = next
	if err := r.write(); err != nil {
		r.record = before
		return err
	}
	return nil
}

// finishAside changes the names. Doing it again is safe.
func (r *run) finishAside() error {
	if r.Kept == "" || r.id == r.Kept {
		return nil
	}
	earlier := filepath.Join(filepath.Dir(r.Folder), r.Name)
	r.at("set aside: folder")
	if err := isFolder(earlier, r.Made); err == nil {
		if err := os.Rename(earlier, r.Folder); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	r.at("set aside: worktree") // the branch can be open only once, and the new copy needs it
	old := *r
	old.Folder = earlier
	if err := old.forgetWorktree(); err != nil {
		return err
	}
	r.at("set aside: our own notes")
	if err := os.Rename(r.place(r.id), r.place(r.Kept)); err != nil {
		return err
	}
	r.id = r.Kept
	r.at("set aside: done")
	return nil
}

// replace sets the copy aside, and makes a new one from the branch in its place. It closes r.
func (r *run) replace(found record, further Further) (made Copy, kept string, err error) {
	before := r.record
	err = r.setAside(found)
	kept = r.Kept
	r.close()
	if err != nil {
		return Copy{}, "", err
	}
	next, err := r.open(r.ctx, further.Name, true)
	if err != nil {
		return Copy{}, kept, err
	}
	defer next.close()
	if next.Name != "" {
		return Copy{}, kept, ErrBusy
	}
	found.Began = before.First
	if further.Run == before.Run {
		found.Began = before.Began
	}
	found.First, found.From, found.Uncommitted, found.again = before.First, before.From, false, true
	made, err = next.create(found, further.Name, further.Ticket, further.Run, further.RunID, []string{found.Start})
	return made, kept, err
}

// RemoveUnsaved is RemoveAnyway for a copy that was never saved, for example because nobody can check it for
// secrets any more. It needs the same proof as Save.
func (c *Copies) RemoveUnsaved(ctx context.Context, name, seen string, gone process.Gone) error {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return err
	}
	defer r.close()
	if (r.Stage == Made || r.Stage == Ready) && !gone.Of(r.RunID) {
		return ErrMayWork
	}
	r.ended = true
	return r.remove(seen)
}

// belongs says if a record may stand at this place of the list. A copy that was just set aside can still be at
// its earlier one.
func (r record) belongs(place string) bool {
	if r.Kept != "" {
		if parts := keptName.FindStringSubmatch(r.Kept); parts == nil || parts[1] != r.Name {
			return false
		}
	}
	return copyName.MatchString(r.Name) && (place == r.Name || r.Kept != "" && place == r.Kept)
}

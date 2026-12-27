package copies

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"syscall"
)

const skillsEnd = "-skills"

// skills is the folder beside the copy for the agent's skills. It's no part of the copy, so nothing in it
// can get into a commit. It goes away with the copy.
func (r *run) skills() string { return r.Folder + skillsEnd }

// SkillFile is a file that WriteSkills makes. Path has "/", such as "tests/SKILL.md".
type SkillFile struct{ Path, Text string }

// SkillWriteError identifies the relative file without exposing local paths in the run log.
type SkillWriteError struct {
	Path string
	Err  error
}

func (e SkillWriteError) Error() string { return fmt.Sprintf("write %s: %v", e.Path, e.Err) }
func (e SkillWriteError) Unwrap() error { return e.Err }

// WriteSkills puts these files, and nothing else, into the folder beside a copy, and returns that folder.
// What an earlier run got there goes away. Without files there is no folder, and it returns "". Call it
// before the agent starts, and after Prepare.
func (c *Copies) WriteSkills(ctx context.Context, name string, files []SkillFile) (folder string, err error) {
	r, err := c.open(ctx, name, false)
	if err != nil {
		return "", err
	}
	defer r.close()
	if r.Stage != Ready {
		return "", fmt.Errorf("the copy %s isn't ready for an agent", name)
	}
	if err := r.renewSkills(len(files) > 0); err != nil {
		return "", explain(err)
	}
	if len(files) == 0 {
		return "", nil
	}
	if err := fill(ctx, r.skills(), files); err != nil {
		return "", errors.Join(err, r.renewSkills(false))
	}
	return r.skills(), nil
}

// renewSkills deletes the folder if it's ours, and makes an empty one if there will be files. The list
// knows about it before anything is in it, so a crash never leaves files that nobody knows about.
func (r *run) renewSkills(wanted bool) error {
	r.at("skills: delete the earlier ones")
	if err := r.deleteFolder(r.skills(), r.SkillsMade); err != nil {
		return err
	}
	if !wanted && r.SkillsMade.Number == 0 {
		return nil // as for most agents
	}
	r.SkillsMade = identityMark{}
	if err := r.write(); err != nil || !wanted {
		return err
	}
	r.at("skills: folder")
	syscall.Rmdir(r.skills()) // only an empty one, from a try that was killed
	var err error
	if r.SkillsMade, err = makeFolder(r.skills()); err != nil {
		return err
	}
	r.at("skills: note the folder")
	return r.write()
}

// fill writes the files. No path can lead out of the folder, whatever is in it, and no file replaces another.
// None can be started as a program.
func fill(ctx context.Context, folder string, files []SkillFile) error {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return explain(err)
	}
	defer root.Close()
	for _, one := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.MkdirAll(filepath.FromSlash(path.Dir(one.Path)), 0o700); err != nil {
			return SkillWriteError{one.Path, explain(err)}
		}
		file, err := root.OpenFile(filepath.FromSlash(one.Path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return SkillWriteError{one.Path, explain(err)}
		}
		_, err = file.WriteString(one.Text)
		if err := errors.Join(err, file.Close()); err != nil {
			return SkillWriteError{one.Path, explain(err)}
		}
	}
	return nil
}

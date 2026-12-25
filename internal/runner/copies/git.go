package copies

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"
)

// variable returns one of the person's variables.
func (c *Copies) variable(name string) string {
	value := ""
	for _, setting := range c.env {
		if key, text, _ := strings.Cut(setting, "="); key == name {
			value = text
		}
	}
	return value
}

// person returns the person's variables without those that steer Git.
func (c *Copies) person(keep ...string) []string {
	return slices.DeleteFunc(slices.Clone(c.env), func(setting string) bool {
		name, _, _ := strings.Cut(setting, "=")
		return strings.HasPrefix(name, "GIT_") && !slices.Contains(keep, name)
	})
}

// quietEnv is what every Git gets that works for us. It reads neither the person's settings nor the
// computer's, asks nothing, downloads nothing, and doesn't write into the person's index.
func (c *Copies) quietEnv(settings ...[2]string) []string {
	folders := slices.DeleteFunc(filepath.SplitList(c.variable("PATH")), func(folder string) bool { return !filepath.IsAbs(folder) })
	env := []string{
		"PATH=" + strings.Join(folders, string(filepath.ListSeparator)), "LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_ATTR_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1",
	}
	for _, name := range []string{"HOME", "TMPDIR", "DEVELOPER_DIR"} {
		if value := c.variable(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	settings = append([][2]string{
		{"core.hooksPath", os.DevNull}, {"core.fsmonitor", "false"}, {"core.untrackedCache", "false"}, {"gc.auto", "0"}, {"maintenance.auto", "false"},
		{"worktree.useRelativePaths", "false"}, {"core.pager", "cat"}, {"advice.addEmbeddedRepo", "false"},
	}, settings...)
	env = append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(len(settings)))
	for i, setting := range settings {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, setting[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, setting[1]))
	}
	return env
}

// gitError is a Git that ended with an error.
type gitError struct {
	command, says string
	code          int
}

func (e *gitError) Error() string {
	return fmt.Sprintf("git %s didn't work: %s", e.command, e.says)
}

// start runs Git. It holds the copy's lock too. So if we are killed, nobody touches the copy before
// this Git has ended.
func (r *run) start(folder string, env []string, in []byte, args ...string) ([]byte, error) {
	program, err := exec.LookPath(r.git)
	if err != nil {
		return nil, errors.New("Git isn't installed on this computer")
	}
	cmd := exec.CommandContext(r.ctx, program, args...)
	cmd.Dir, cmd.Env = folder, env
	cmd.ExtraFiles = []*os.File{r.lock}
	if r.holds != nil {
		cmd.ExtraFiles = append(cmd.ExtraFiles, r.holds)
	}
	var out, problem bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(in), &out, &problem
	err = cmd.Run()
	if r.ctx.Err() != nil {
		return nil, r.ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		failed := &gitError{args[0], firstProblem(problem.String()), exit.ExitCode()}
		if r.lacksRoom(problem.String()) {
			return nil, fmt.Errorf("%w (%w)", ErrDiskFull, failed)
		}
		return nil, failed
	}
	if err != nil {
		return nil, fmt.Errorf("start Git: %w", err)
	}
	return out.Bytes(), nil
}

// lacksRoom says whether a full disk is the likely reason why Git failed. Git often says only that
// it couldn't write.
func (r *run) lacksRoom(problem string) bool {
	if strings.Contains(problem, "No space left on device") || strings.Contains(problem, "unable to write") {
		return true
	}
	const little = 20 << 20 // macOS stops a while before zero
	for _, folder := range []string{r.here(), r.Common, r.place(r.id)} {
		if room, err := freeRoom(folder); err == nil && room < little {
			return true
		}
	}
	return false
}

// firstProblem picks the line that says why, and makes it safe to show. It may hold names of files
// that the agent chose.
func firstProblem(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	line := lines[0]
	for _, other := range lines {
		if strings.HasPrefix(other, "fatal: ") || strings.HasPrefix(other, "error: ") {
			line = other
			break
		}
	}
	line = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, line)
	if letters := []rune(line); len(letters) > 300 {
		line = string(letters[:300]) + "..."
	}
	return line
}

// explain turns the system's words about a full disk into ours.
func explain(err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return ErrDiskFull
	}
	return err
}

// inProject runs Git on the project's own data, for its branches and its list of worktrees. Git
// always reads the project's settings there. So every program that they name is switched off.
func (r *run) inProject(in []byte, args ...string) ([]byte, error) {
	return r.inRepository(r.Common, in, args...)
}

func (r *run) inRepository(common string, in []byte, args ...string) ([]byte, error) {
	off, err := r.switchOff(common)
	if err != nil {
		return nil, err
	}
	return r.start(common, append(r.quietEnv(off...), "GIT_DIR="+common), in, args...)
}

// switchOff finds programs in the project's settings that have a name of their own. An empty hooks
// folder isn't enough: since Git 2.54, settings can name hooks too.
func (r *run) switchOff(common string) ([][2]string, error) {
	if off, known := r.off[common]; known {
		return off, nil
	}
	out, err := r.start(common, append(r.quietEnv(), "GIT_DIR="+common), nil, "config", "--null", "--name-only", "--get-regexp", `^(hook|filter)\.`)
	var failed *gitError
	if errors.As(err, &failed) && failed.code == 1 {
		r.off[common] = nil // there are none
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var off [][2]string
	for _, key := range fields(out) {
		first, last := strings.Index(key, "."), strings.LastIndex(key, ".")
		if first == last {
			continue
		}
		if key[:first] == "hook" {
			off = append(off, [2]string{key[:last] + ".enabled", "false"})
			continue
		}
		for _, program := range []string{"clean", "smudge", "process"} {
			off = append(off, [2]string{key[:last] + "." + program, ""})
		}
		off = append(off, [2]string{key[:last] + ".required", "false"})
	}
	r.off[common] = off
	return off, nil
}

// fields splits what Git writes with its option for a zero byte after each part.
func fields(out []byte) []string {
	if len(out) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// hash returns the commit of a branch, or nothing if there is no such branch.
func (r *run) hash(common, ref string) (string, error) {
	out, err := r.inRepository(common, nil, "for-each-ref", "--format=%(refname) %(objectname)", ref)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(out)) {
		// Git also lists names that only match. A branch's name never contains a space.
		if found, hash, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " "); found == ref {
			return hash, nil
		}
	}
	return "", nil
}

// moveBranch moves our branch, and only if it is still where we think.
func (r *run) moveBranch(to, from string) error {
	if from == "" {
		from = strings.Repeat("0", len(to))
	}
	_, err := r.inProject(nil, "update-ref", "-m", "run "+r.Name, "refs/heads/"+r.Branch, to, from)
	return err
}

// makeShadow makes our own Git folder for the copy. It has its own index and settings, and shares
// only the project's objects. The copy itself never says where Git's data is.
func (r *run) makeShadow() error {
	if err := os.MkdirAll(filepath.Join(r.shadow(), "refs"), 0o700); err != nil {
		return err
	}
	// What the person ignores in this project, without saying so in a commit.
	for _, name := range []string{"exclude", "attributes"} {
		text, err := os.ReadFile(filepath.Join(r.Common, "info", name))
		if err != nil {
			continue // Git ignores that too
		}
		if err := os.MkdirAll(filepath.Join(r.shadow(), "info"), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(r.shadow(), "info", name), text, 0o600); err != nil {
			return err
		}
	}
	return bareSettings(r.shadow(), r.Format)
}

// bareSettings writes the least that Git needs to work with a folder of ours.
func bareSettings(folder, format string) error {
	settings := "[core]\n\trepositoryformatversion = 1\n\tbare = false\n[extensions]\n\tobjectFormat = " + format + "\n"
	if err := os.WriteFile(filepath.Join(folder, "config"), []byte(settings), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "HEAD"), []byte("ref: refs/heads/none\n"), 0o600)
}

// inCopy runs Git on the files of the copy.
func (r *run) inCopy(in []byte, args ...string) ([]byte, error) {
	return r.withIndex("index", in, args...)
}

func (r *run) withIndex(index string, in []byte, args ...string) ([]byte, error) {
	env := append(r.quietEnv(r.Settings...),
		"GIT_DIR="+r.shadow(), "GIT_WORK_TREE="+r.here(), "GIT_INDEX_FILE="+filepath.Join(r.shadow(), index), "GIT_OBJECT_DIRECTORY="+filepath.Join(r.Common, "objects"),
		"GIT_AUTHOR_NAME="+r.Author, "GIT_AUTHOR_EMAIL="+r.Email, "GIT_COMMITTER_NAME="+r.Author, "GIT_COMMITTER_EMAIL="+r.Email)
	if r.rulesFrom != "" {
		env = append(env, "GIT_ATTR_SOURCE="+r.rulesFrom)
	}
	return r.start(r.here(), env, in, args...)
}

var versionNumber = regexp.MustCompile(`(\d+)\.(\d+)[\d.]*`)

// checkVersion refuses a Git that doesn't know the variables which keep it quiet.
func (r *run) checkVersion() error {
	out, err := r.start(r.list, r.quietEnv(), nil, "version")
	if err != nil {
		return err
	}
	found := versionNumber.FindStringSubmatch(string(out))
	if found == nil {
		return errors.New("Git doesn't say which version it is")
	}
	major, _ := strconv.Atoi(found[1])
	minor, _ := strconv.Atoi(found[2])
	if major < 2 || major == 2 && minor < 34 {
		return fmt.Errorf("this computer has Git %s. Runs need version 2.34 or newer", found[0])
	}
	return nil
}

// isInside compares only the spelling. A disk may know a folder under other spellings too, so this is
// good enough to open something, but not to keep it closed. For that, there is mayLieIn.
func isInside(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, "/")+"/")
}

// mayLieIn says whether a path is a folder or lies in it, however both are written: in capitals, with
// é as one letter or two, or by a second path to the same disk. It asks the disk what each folder on
// the way up is. In doubt, it says yes.
func mayLieIn(path, folder string) bool {
	if isInside(path, folder) {
		return true
	}
	there, at := nearest(path)
	closed, err := os.Stat(folder)
	if errors.Is(err, fs.ErrNotExist) {
		// The folder may still appear. Until then, all that is missing in the same place could be it.
		_, closed = nearest(folder)
		return at == nil || closed == nil || there != path && os.SameFile(at, closed)
	}
	if err != nil || at == nil {
		return true
	}
	for !os.SameFile(at, closed) {
		parent := filepath.Dir(there)
		if parent == there {
			return false
		}
		if there, at = nearest(parent); at == nil {
			return true
		}
	}
	return true
}

// nearest goes up from a path to the first folder or file that we can look at.
func nearest(path string) (string, fs.FileInfo) {
	for {
		if info, err := os.Stat(path); err == nil {
			return path, info
		}
		parent := filepath.Dir(path)
		if parent == path {
			return path, nil
		}
		path = parent
	}
}

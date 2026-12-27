// Package programs looks at the programs that agents need on this computer. It asks a program one short
// question, for example for its version, and never more. What a program prints can name a person or a
// folder, so it never gets into an error or a log.
package programs

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
)

const (
	limit      = 20 * time.Second // for one answer
	mostOutput = 4096             // bytes. A version is much shorter
)

var (
	ErrNoAnswer = errors.New("the program didn't answer in time")
	ErrFailed   = errors.New("the program ended with an error")
)

// Ask starts a program, waits for its end and returns what it printed. The helper is as in
// process.Command. Afterwards nothing goes on running, also nothing that the program started itself.
func Ask(ctx context.Context, helper, env []string, path string, words ...string) (string, error) {
	folder, err := os.MkdirTemp("", "workbench-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(folder)
	if folder, err = filepath.EvalSymlinks(folder); err != nil {
		return "", err
	}
	place := filepath.Join(folder, "empty") // where the program starts
	if err := os.Mkdir(place, 0o700); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	program, err := process.Start(process.Command{
		Helper: helper, Area: area.Light, Run: "check-" + rand.Text(), Record: filepath.Join(folder, "processes.json"),
		Path: path, Args: words, Env: env, Folder: place, Longest: 2 * limit, // we end it earlier, unless something froze us
	})
	if err != nil {
		return "", err
	}
	program.Stdin.Close()
	defer context.AfterFunc(ctx, program.Kill)()
	go io.Copy(io.Discard, program.Stderr)
	out, _ := io.ReadAll(io.LimitReader(program.Stdout, mostOutput+1))
	if len(out) > mostOutput {
		program.Kill()
	}
	io.Copy(io.Discard, program.Stdout)
	end := program.Wait()
	switch {
	case ctx.Err() != nil:
		return "", ErrNoAnswer
	case len(out) > mostOutput:
		return "", errors.New("the program printed too much")
	case end.Code != 0:
		return "", ErrFailed
	}
	return string(out), nil
}

// On a Mac, this is only a placeholder until Apple's tools for developers are installed.
const placeholder = "/usr/bin/git"

// OldestGit is the first one that knows the variables which keep it quiet. Runs refuse an older one.
const OldestGit = "2.34"

var gitVersion = regexp.MustCompile(`^git version (\d{1,6})\.(\d{1,6})(\.\d{1,6})?`)

// GitVersion reads what "git version" prints, and says whether this Git is too old for agents.
func GitVersion(printed string) (version string, tooOld bool, err error) {
	found := gitVersion.FindStringSubmatch(printed)
	if found == nil {
		return "", false, errors.New("this program doesn't look like Git")
	}
	var major, minor, oldMajor, oldMinor int
	fmt.Sscan(found[1], &major) // at most six digits, so this can't fail
	fmt.Sscan(found[2], &minor)
	fmt.Sscanf(OldestGit, "%d.%d", &oldMajor, &oldMinor)
	return found[1] + "." + found[2] + found[3], major < oldMajor || major == oldMajor && minor < oldMinor, nil
}

// Git returns the version of the Git here, or exec.ErrNotFound if it isn't installed.
func Git(ctx context.Context, helper []string, look func(string) (string, error)) (version string, tooOld bool, err error) {
	path, err := look("git")
	if err != nil {
		return "", false, err
	}
	env := basics(os.Getenv)
	if real, _ := filepath.EvalSymlinks(path); runtime.GOOS == "darwin" && real == placeholder {
		path, err = behindPlaceholder(func(path string, words ...string) (string, error) { return Ask(ctx, helper, env, path, words...) })
		if err != nil {
			return "", false, err
		}
	}
	out, err := Ask(ctx, helper, env, path, "--version")
	if err != nil {
		return "", false, fmt.Errorf("ask Git for its version: %w", err)
	}
	return GitVersion(out)
}

// behindPlaceholder returns Apple's real Git. Starting the placeholder without it would open a window
// that offers to install something.
func behindPlaceholder(ask func(path string, words ...string) (string, error)) (string, error) {
	folder, err := ask("/usr/bin/xcode-select", "-p")
	if errors.Is(err, ErrFailed) {
		return "", exec.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("look for Apple's tools: %w", err)
	}
	path := filepath.Join(strings.TrimSpace(folder), "usr/bin/git")
	if _, err := os.Stat(path); err != nil || !filepath.IsAbs(path) {
		return "", exec.ErrNotFound
	}
	return path, nil
}

// basics is all that Git gets from the person's environment.
func basics(get func(string) string) (env []string) {
	for _, name := range []string{"HOME", "PATH", "LANG"} {
		if value := get(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// WiderPath adds the usual folders for programs to a list like $PATH. An app that wasn't started from a
// terminal doesn't know them, and wouldn't find programs that work in a terminal.
func WiderPath(path, home string) string {
	folders := filepath.SplitList(path)
	extra := []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin"}
	var missing []string
	for _, name := range []string{"claude", "codex", "opencode"} {
		if folder := fromNvm(home, name); folder != "" {
			extra = append(extra, folder)
		} else {
			missing = append(missing, name)
		}
	}
	for _, name := range missing {
		extra = append(extra, fromFnm(home, name))
	}
	for _, folder := range extra {
		if folder != "" && !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}
	return strings.Join(folders, string(filepath.ListSeparator))
}

// Beside says if a program that we never start is where only its own installer or a Node version manager puts it. These places aren't in
// WiderPath, because what else lies there is no business of ours.
func Beside(home, name string) bool {
	if _, err := exec.LookPath(filepath.Join(home, "."+name+"-code/bin", name)); err == nil {
		return true
	}
	return fromNvm(home, name) != "" || fromFnm(home, name) != ""
}

func fromNvm(home, name string) string {
	return fromNode(filepath.Join(home, ".nvm/versions/node"), "bin", name)
}

func fromFnm(home, name string) string {
	for _, root := range []string{".local/share/fnm", "Library/Application Support/fnm"} {
		if folder := fromNode(filepath.Join(home, root, "node-versions"), "installation/bin", name); folder != "" {
			return folder
		}
	}
	return ""
}

// Only a shell knows which Node version is in use. Take the newest that has the program.
func fromNode(versions, bin, name string) (folder string) {
	all, _ := os.ReadDir(versions)
	var newest [3]int
	for _, one := range all {
		var number [3]int
		if !nodeVersion.MatchString(one.Name()) {
			continue
		}
		if n, _ := fmt.Sscanf(one.Name(), "v%d.%d.%d", &number[0], &number[1], &number[2]); n != 3 {
			continue
		}
		programs := filepath.Join(versions, one.Name(), bin)
		if _, err := exec.LookPath(filepath.Join(programs, name)); err == nil && slices.Compare(number[:], newest[:]) > 0 {
			folder, newest = programs, number
		}
	}
	return folder
}

var nodeVersion = regexp.MustCompile(`^v[0-9]+[.][0-9]+[.][0-9]+$`)

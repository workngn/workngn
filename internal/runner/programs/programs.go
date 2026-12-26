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
		Helper: helper, Run: "check-" + rand.Text(), Record: filepath.Join(folder, "processes.json"),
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

var gitVersion = regexp.MustCompile(`^git version \d`)

// Git returns nil if Git works here, and exec.ErrNotFound if it isn't installed.
func Git(ctx context.Context, helper []string, look func(string) (string, error)) error {
	path, err := look("git")
	if err != nil {
		return err
	}
	env := basics(os.Getenv)
	if real, _ := filepath.EvalSymlinks(path); runtime.GOOS == "darwin" && real == placeholder {
		path, err = behindPlaceholder(func(path string, words ...string) (string, error) { return Ask(ctx, helper, env, path, words...) })
		if err != nil {
			return err
		}
	}
	out, err := Ask(ctx, helper, env, path, "--version")
	if err != nil {
		return fmt.Errorf("ask Git for its version: %w", err)
	}
	if !gitVersion.MatchString(out) {
		return errors.New("this program doesn't look like Git")
	}
	return nil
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
	for _, folder := range []string{filepath.Join(home, ".local/bin"), "/opt/homebrew/bin", "/usr/local/bin",
		fromNvm(home, "claude"), fromNvm(home, "codex"), fromNvm(home, "opencode")} {
		if folder != "" && !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}
	return strings.Join(folders, string(filepath.ListSeparator))
}

// Beside says if a program that we never start is where only its own installer or nvm puts it. These places aren't in
// WiderPath, because what else lies there is no business of ours.
func Beside(home, name string) bool {
	if _, err := exec.LookPath(filepath.Join(home, "."+name+"-code/bin", name)); err == nil {
		return true
	}
	return fromNvm(home, name) != ""
}

// fromNvm returns the folder where nvm keeps a program, or nothing. Nvm has one folder for each version
// of Node, and only a shell knows which one is in use. So we take the newest that has the program.
func fromNvm(home, name string) (folder string) {
	versions := filepath.Join(home, ".nvm/versions/node")
	all, _ := os.ReadDir(versions)
	var newest [3]int
	for _, one := range all {
		var number [3]int
		if n, _ := fmt.Sscanf(one.Name(), "v%d.%d.%d", &number[0], &number[1], &number[2]); n != 3 {
			continue
		}
		programs := filepath.Join(versions, one.Name(), "bin")
		if _, err := exec.LookPath(filepath.Join(programs, name)); err == nil && slices.Compare(number[:], newest[:]) > 0 {
			folder, newest = programs, number
		}
	}
	return folder
}

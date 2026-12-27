// Package claude is Claude Code as one of the coding tools, see the package tool. It is the only place that
// knows how Claude Code is started and what it writes. What every tool needs, such as limits, stopping and
// hiding secrets, is in the package tool.
package claude

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"

	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/tool"
)

// OldestVersion is the version whose messages we know. Older ones are refused.
const OldestVersion = "2.1.358"

// Tool is Claude Code on this computer. Look needs the first two fields, and an area of ours needs the others too.
type Tool struct {
	Helper []string                          // as in tool.Job
	Find   func(name string) (string, error) // finds a program, and returns exec.ErrNotFound if it isn't there
	// Home is a folder of ours for the sessions beside a Workngn on this computer, see beside.go. Without it, Claude Code
	// doesn't start there.
	Home string
	// Address is where Anthropic answers. Empty means the real one, or nobody if this program may start only a
	// pretend Claude Code. Only a test uses another.
	Address string
	// Tell hears what the relay changed or refused beside a Workngn, see relay.Service. Usually nil.
	Tell func(string)

	// KeyForAll gives Claude Code the key on every computer, and not only in our area, whose relay keeps it. The first
	// real runs try whether a command can find it there.
	KeyForAll bool
	// NotBeside refuses to start beside a Workngn on this computer.
	NotBeside bool
	// NoWorkspace leaves out our tools for the workspace.
	NoWorkspace bool

	home    string   // the person's. Empty means the real one
	library string   // the one of Sandbox Runtime. Empty means the real one
	managed []string // where a company keeps settings for this computer. Nil means the usual places
}

func (Tool) Name() tool.Name { return tool.Claude }

// ProjectFiles has the general name too, for projects that only have that one.
func (Tool) ProjectFiles() []string { return []string{"CLAUDE.md", "AGENTS.md"} }

func (t Tool) Can() tool.Can {
	return tool.Can{Messages: true, CommandList: true, OneCommand: true, OnlyReads: true, Workspace: !t.NoWorkspace, Skills: true, Cost: tool.Reported}
}

func (t Tool) Remembers(session string) bool {
	if home, err := t.person(); err == nil {
		if local, err := t.beside(home); local != nil || err != nil {
			return t.remembersBeside(session)
		}
	}
	return remembers(session)
}

// Look asks only for the version, so it can't know if the person is signed in.
func (t Tool) Look(ctx context.Context) tool.Found {
	if errors.Is(System(), process.ErrNotHere) {
		return tool.Found{State: tool.Unsupported}
	}
	path, err := t.Find("claude")
	if errors.Is(err, exec.ErrNotFound) {
		return tool.Found{State: tool.Missing}
	}
	if err != nil {
		return tool.Found{State: tool.Unclear}
	}
	version, err := ready(ctx, t.Helper, path)
	switch {
	case err == nil:
		return t.lookBeside(ctx, version)
	case errors.Is(err, errTooOld):
		return tool.Found{State: tool.TooOld, Version: version}
	case errors.Is(err, errNeedsPackages), errors.Is(err, programs.ErrBlocked):
		return tool.Found{State: tool.NeedsPackages}
	case errors.Is(err, tool.ErrNotTheRealOne):
		return tool.Found{State: tool.OnlyFound}
	}
	return tool.Found{State: tool.Unclear}
}

// Program finds the Claude Code that a run starts, and checks its version. The error says what to do.
func (t Tool) Program(ctx context.Context) (string, error) {
	if home, err := t.person(); err != nil {
		return "", err
	} else if local, err := t.beside(home); err != nil {
		return "", err
	} else if local != nil && t.NotBeside {
		return "", area.ErrOpen
	}
	path, err := t.Find("claude")
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("Claude Code isn't installed on this computer. Install it: https://code.claude.com/docs/en/setup")
	}
	if err != nil {
		return "", fmt.Errorf("look for Claude Code: %w", err)
	}
	_, err = ready(ctx, t.Helper, path)
	return path, err
}

var versionText = regexp.MustCompile(`^(\d+\.\d+\.\d+) \(Claude Code\)\s*$`)

// What is wrong, if ready can tell. The third one is process.ErrNotHere.
var (
	errTooOld        = errors.New("too old")
	errNeedsPackages = errors.New("agents need the system packages bubblewrap and socat. Install them and try again")
)

// ready says if Claude Code can work here, and which version it is. The helper is as in tool.Job.
func ready(ctx context.Context, helper []string, path string) (version string, err error) {
	if err := System(); err != nil {
		return "", err
	}
	if err := tool.OnlyPretend(path); err != nil {
		return "", err
	}
	out, err := programs.Ask(ctx, helper, environment(os.Getenv, os.TempDir(), os.TempDir()), path, "--version")
	if err != nil {
		return "", fmt.Errorf("Claude Code doesn't start: %w", err)
	}
	found := versionText.FindStringSubmatch(out)
	if found == nil {
		return "", errors.New("this program doesn't look like Claude Code")
	}
	version = found[1]
	if tool.Older(version, OldestVersion) {
		return version, fmt.Errorf("Claude Code %s is %w. Update it to %s or newer", version, errTooOld, OldestVersion)
	}
	return version, nil
}

var sessionID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// remembers says if Claude Code still has a session on this computer. It deletes them after a while. We
// only look if the file is there, and never into it.
func remembers(session string) bool {
	if !sessionID.MatchString(session) {
		return false
	}
	folder := os.Getenv("CLAUDE_CONFIG_DIR")
	if folder == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		folder = filepath.Join(home, ".claude")
	}
	return hasSession(folder, session)
}

// hasSession looks into a folder with Claude Code's settings.
func hasSession(folder, session string) bool {
	projects, _ := os.ReadDir(filepath.Join(folder, "projects"))
	return slices.ContainsFunc(projects, func(project os.DirEntry) bool {
		info, err := os.Stat(filepath.Join(folder, "projects", project.Name(), session+".jsonl"))
		return err == nil && info.Mode().IsRegular() && info.Size() > 0
	})
}

// System says what is missing on this computer besides Claude Code, for example process.ErrNotHere.
func System() error { return system(runtime.GOOS, exec.LookPath, programs.Bubblewrap) }

// system says what is missing for the sandbox. Without it, no agent runs.
func system(goos string, look func(string) (string, error), bubblewrap func() error) error {
	switch goos {
	case "darwin":
		return nil
	case "linux":
		for _, name := range []string{"bwrap", "socat"} {
			if _, err := look(name); err != nil {
				return errNeedsPackages
			}
		}
		return bubblewrap()
	}
	return process.ErrNotHere
}

// Start is called by tool.Start.
func (t Tool) Start(asked tool.Job) (tool.Run, error) {
	if err := System(); err != nil {
		return nil, err
	}
	home, err := t.person()
	if err != nil {
		return nil, err
	}
	if local, err := t.beside(home); err != nil {
		return nil, err
	} else if local != nil && t.NotBeside {
		return nil, area.ErrOpen
	} else if local != nil {
		return t.startBeside(home, *local, asked)
	}
	// This key was only for our area.
	if t.Home != "" && asked.APIKey != nil && !t.KeyForAll {
		return nil, errors.New("the Workngn on this computer went away just now. Start the agent again")
	}
	job := work{Job: asked}
	if err := job.check(home); err != nil {
		return nil, err
	}
	job, home = work{Job: job.Spelled()}, tool.Spelled(home)
	if err := job.makeShort(); err != nil {
		return nil, err
	}
	arguments, err := job.write(home)
	if err != nil {
		os.RemoveAll(job.Short)
		return nil, err
	}
	// The copy has no .git. Without the ceiling, Git would look for a project further up.
	env := append(environment(os.Getenv, job.Temp, cmp.Or(job.Short, job.Temp)), "GIT_CEILING_DIRECTORIES="+filepath.Dir(job.Copy))
	if job.Workspace != nil {
		env = append(env, "ENABLE_TOOL_SEARCH=false") // otherwise our tools could be missing from its first message
	}
	if job.APIKey != nil {
		env = append(env, "ANTHROPIC_API_KEY="+job.APIKey())
	}
	return tool.Launch(t, job.Job, area.Its, home, arguments, env, language{job: job})
}

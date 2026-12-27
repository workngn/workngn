// Package codex is OpenAI's Codex as one of the coding tools, see the package tool. It is the only place that
// knows how Codex is started and what it writes. We talk to "codex app-server", in lines of JSON.
//
// Nobody can choose Codex yet, and the real one never worked with this. What is written here comes from its
// documentation and its public source, version 0.180.0. Before anyone may choose it, its protections must be
// tried with the real program, see docs/architecture.md.
package codex

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/tool"
)

// OldestVersion is the version whose messages we know. Older ones are refused.
const OldestVersion = "0.180.0"

// Tool is Codex on this computer.
type Tool struct {
	Helper []string                          // as in tool.Job. Only Look needs it, and Find
	Find   func(name string) (string, error) // finds a program, and returns exec.ErrNotFound if it isn't there
	// Home is a folder of ours for Codex, instead of ~/.codex. Each session has its own folder in it, with its
	// settings and what was said. The agent can't open it.
	Home       string
	Connection string
	LoginID    string // identifies the owner-approved ticket on this connection
	ChatGPT    bool   // use only the ChatGPT account that Codex manages in this folder
	system     string // the folder with the computer's settings for Codex. Empty means the usual one
}

func (Tool) Name() tool.Name { return tool.Codex }

func (Tool) ProjectFiles() []string { return []string{"AGENTS.md"} }

// Can says no to a list of commands: in Codex's own rules, "allow" means outside of the sandbox. So we never
// write such a rule, and the list is only advice.
func (Tool) Can() tool.Can { return tool.Can{Messages: true, Cost: tool.Estimated} }

func (t Tool) Remembers(session string) bool { return remembers(t.Home, session) }

var versionText = regexp.MustCompile(`^codex(?:-cli)? (\d+\.\d+\.\d+)\s*$`)

// Look asks only for the version, so it can't know if a key works.
func (t Tool) Look(ctx context.Context) tool.Found {
	switch err := system(); {
	case errors.Is(err, process.ErrNotHere):
		return tool.Found{State: tool.Unsupported}
	case err != nil:
		return tool.Found{State: tool.NeedsPackages}
	}
	path, err := t.Find("codex")
	if errors.Is(err, exec.ErrNotFound) {
		return tool.Found{State: tool.Missing}
	}
	if err != nil || tool.OnlyPretend(path) != nil {
		return tool.Found{State: tool.Unclear}
	}
	// A launcher may create caches in HOME before we have even connected
	// the tool. Keep those files and permissions away from sign-in folders.
	probe, err := os.MkdirTemp("", "workngn-codex-version-")
	if err != nil {
		return tool.Found{State: tool.Unclear}
	}
	defer os.RemoveAll(probe)
	out, err := programs.Ask(ctx, t.Helper, environment(os.Getenv, probe, probe), path, "--version")
	found := versionText.FindStringSubmatch(out)
	if err != nil || found == nil {
		return tool.Found{State: tool.Unclear}
	}
	if tool.Older(found[1], OldestVersion) {
		return tool.Found{State: tool.TooOld, Version: found[1]}
	}
	return tool.Found{State: tool.Ready, Version: found[1]}
}

// system says what is missing for the sandbox. Without it, no agent runs.
func system() error {
	switch runtime.GOOS {
	case "darwin":
		return nil
	case "linux":
		err := programs.Bubblewrap()
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("agents need the system package bubblewrap. Install it and try again")
		}
		return err
	}
	return process.ErrNotHere
}

var sessionID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// folderOf finds the folder that holds a session, or nothing.
func folderOf(home, session string) string {
	if !filepath.IsAbs(home) || !sessionID.MatchString(session) {
		return ""
	}
	// Only the layout below home is a pattern.
	found, _ := fs.Glob(os.DirFS(home), "*/sessions/*/*/*/rollout-*-"+session+".jsonl")
	if len(found) != 1 {
		return ""
	}
	first, _, _ := strings.Cut(found[0], "/")
	return filepath.Join(home, first)
}

func remembers(home, session string) bool { return folderOf(home, session) != "" }

// Start is called by tool.Start.
func (t Tool) Start(asked tool.Job) (tool.Run, error) {
	if err := errors.Join(system(), tool.OnlyPretend(asked.Program)); err != nil {
		return nil, err
	}
	if asked.Skills != "" {
		return nil, fmt.Errorf("%w yet: skills", tool.ErrCannot)
	}
	if t.ChatGPT {
		if asked.APIKey != nil {
			return nil, errors.New("Codex can't use an API key with a ChatGPT sign-in")
		}
	} else if asked.APIKey == nil || asked.APIKey() == "" {
		return nil, errors.New("Codex needs a key from the OpenAI platform")
	}
	if asked.Model != "" {
		if _, known := prices.Listed(prices.OpenAI, asked.Model, time.Now()); !known {
			return nil, noPrice(asked.Model)
		}
	}
	home, err := os.UserHomeDir()
	if err == nil {
		home, err = filepath.EvalSymlinks(home)
	}
	if err == nil {
		err = os.MkdirAll(t.Home, 0o700)
	}
	if err == nil {
		t.Home, err = filepath.EvalSymlinks(t.Home)
	}
	if err != nil {
		return nil, err
	}
	t.Home = tool.Spelled(t.Home)
	job := work{Job: asked, chatGPT: t.ChatGPT, all: t.Home, system: cmp.Or(t.system, "/etc/codex")}
	if err := job.check(home); err != nil {
		return nil, err
	}
	job.Job, home = job.Spelled(), tool.Spelled(home)
	if t.ChatGPT && !enrollment.MatchString(t.LoginID) {
		return nil, errors.New("this ticket needs a Codex sign-in")
	}
	if job.GoesOn {
		if job.home = folderOf(t.Home, job.Session); job.home == "" {
			return nil, errors.New("Codex doesn't have this session any more")
		}
	} else {
		job.home = filepath.Join(t.Home, filepath.Base(job.Run))
		if t.ChatGPT {
			if _, err := t.generation(filepath.Join(t.Home, "pending", t.LoginID)); err != nil {
				return nil, err
			}
			if err := claimLogin(t.Home, t.LoginID, job.Run); err != nil {
				return nil, err
			}
		} else if err := os.Mkdir(job.home, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	var release func() error
	if t.ChatGPT {
		if err := checkReservation(job.home, t.LoginID); err != nil {
			return nil, err
		}
		job.reservation, job.connection = job.home, t.Connection
		job.generation, err = t.generation(job.reservation)
		if err != nil {
			return nil, err
		}
		if job.generation != "" {
			job.home, release, err = borrowProfile(t.Home, job.generation, job.reservation)
			if err != nil {
				if errors.Is(err, errProfileBusy) && !job.GoesOn && job.active() {
					err = errors.Join(err, os.Rename(job.reservation, filepath.Join(t.Home, "pending", t.LoginID)))
				}
				return nil, err
			}
		}
	}
	job.wanted = job.settings(home, os.Getenv)
	var started tool.Run
	if err = os.WriteFile(filepath.Join(job.home, "config.toml"), []byte(toml(job.wanted)), 0o600); err == nil {
		started, err = tool.Launch(t, job.Job, area.Its, home, []string{"app-server", "--strict-config"}, environment(os.Getenv, job.home, job.Temp), &language{job: job})
	}
	return holdProfile(started, err, release)
}

func noPrice(model string) error {
	return fmt.Errorf("nobody knows what the model %s costs, so its limit would be empty", tool.Short(model))
}

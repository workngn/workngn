// Package kimi is Kimi, the coding tool of Moonshot AI, as one of the coding tools, see the package tool. It is the only
// place that knows how Kimi is started and what it writes. We talk to "kimi acp", in lines of JSON. Nothing else needs this
// package: whoever removes it leaves the other coding tools as they are.
//
// Kimi has no protection of its own. So it runs inside Sandbox Runtime, another program, and it reaches the AI service only
// through our relay, which keeps the key and counts the cost. Besides, it asks us before each use of a tool, and we answer by
// the rules of the project.
//
// No release may start it, see tool.KimiIsOn. Everything here comes from its public description and source of version
// 2.11.0. The real program was never tried.
package kimi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"time"

	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
	"workbench/internal/runner/relay"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
)

// Version is the only one that is accepted, not even a newer one: another version could protect less, or say something else.
// A new one comes here after it was tried.
const Version = "2.11.0"

// Tool is Kimi on this computer.
type Tool struct {
	Helper []string                          // as in tool.Job
	Find   func(name string) (string, error) // finds a program, and returns exec.ErrNotFound if it isn't there
	// Home is a folder of ours for Kimi. Each session has its own folder in it, with its settings and what was said.
	Home string
	// Address is empty for the real AI service. Only a test uses another one.
	Address string

	library string                                              // the one of Sandbox Runtime. Empty means the real one
	managed []string                                            // where a company keeps settings for this computer. Nil means the usual place
	listen  func(network, address string) (net.Listener, error) // nil means net.Listen
}

func (Tool) Name() tool.Name { return tool.Kimi }

func (Tool) ProjectFiles() []string { return []string{"AGENTS.md"} }

func (Tool) Can() tool.Can {
	return tool.Can{CommandList: true, OneCommand: true, Cost: tool.Estimated}
}

func (t Tool) Remembers(session string) bool { return folderOf(t.Home, session) != "" }

// Look asks both programs only for their version, so it can't know if a key works.
func (t Tool) Look(ctx context.Context) tool.Found {
	switch err := srt.System(); {
	case errors.Is(err, process.ErrNotHere):
		return tool.Found{State: tool.Unsupported}
	case err != nil:
		return tool.Found{State: tool.NeedsPackages, Detail: err.Error()}
	}
	path, err := t.Find("kimi")
	if errors.Is(err, exec.ErrNotFound) {
		return tool.Found{State: tool.Missing}
	}
	if err != nil {
		return tool.Found{State: tool.Unclear}
	}
	if err := tool.OnlyPretend(path); err != nil {
		return tool.Found{State: tool.Unclear}
	}
	if err := oneFile(path); err != nil {
		return tool.Found{State: tool.Unclear, Detail: err.Error()}
	}
	version, err := t.finder().Version(ctx, path, versionText)
	switch {
	case err != nil:
		return tool.Found{State: tool.Unclear}
	case tool.Older(version, Version):
		return tool.Found{State: tool.TooOld, Version: version}
	case version != Version:
		return tool.Found{State: tool.Unclear, Version: version, Detail: "Agents work only with Kimi " + Version + "."}
	}
	if _, err := t.finder().Program(ctx); err != nil {
		return tool.Found{State: tool.NeedsPackages, Version: version, Detail: errNoSandbox.Error()}
	}
	return tool.Found{State: tool.Ready, Version: version}
}

var errNoSandbox = errors.New("Kimi has no protection of its own. It needs the program Sandbox Runtime, version " + srt.Version)

var versionText = regexp.MustCompile(`^(?:kimi )?v?(\d+\.\d+\.\d+)\s*$`)

// oneFile refuses the Kimi of npm. That is a script with many files around it, and the sandbox opens only the program.
func oneFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	begin := make([]byte, 2)
	if _, err := file.Read(begin); err != nil || string(begin) == "#!" {
		return errors.New("Agents work only with the Kimi of its own installer, not with the one of npm.")
	}
	return nil
}

func (t Tool) finder() srt.Finder {
	return srt.Finder{Helper: t.Helper, Find: t.Find, Environment: func(get func(string) string, empty string) []string {
		return environment(get, folders{all: empty}, empty)
	}}
}

var sessionID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,100}$`)

const sessionFile = "session" // holds the ID of the session, out of the agent's reach

// folderOf finds the folder that holds a session, or nothing.
func folderOf(home, session string) string {
	if !filepath.IsAbs(home) || !sessionID.MatchString(session) {
		return ""
	}
	all, _ := os.ReadDir(home)
	for _, one := range all {
		folder := filepath.Join(home, one.Name())
		if text, err := os.ReadFile(filepath.Join(folder, sessionFile)); err == nil && string(text) == session {
			return folder
		}
	}
	return ""
}

// theirSettings are the places of settings that come before ours, whatever we say.
func (t Tool) theirSettings() []string {
	if t.managed != nil {
		return t.managed
	}
	if runtime.GOOS == "darwin" {
		return []string{"/Library/Application Support/Kimi/Code"}
	}
	return []string{"/etc/kimi/code"}
}

// something says if there is a file, or a folder that isn't empty. If we can't look, there may be.
func something(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if !info.IsDir() {
		return true
	}
	inside, err := os.ReadDir(path)
	return err != nil || len(inside) > 0
}

// Start is called by tool.Start.
func (t Tool) Start(asked tool.Job) (_ tool.Run, err error) {
	if err := errors.Join(srt.System(), tool.OnlyPretend(asked.Program)); err != nil {
		return nil, err
	}
	if err := oneFile(asked.Program); err != nil {
		return nil, err
	}
	if asked.Skills != "" {
		return nil, fmt.Errorf("%w yet: skills", tool.ErrCannot)
	}
	if asked.Level != "" {
		return nil, fmt.Errorf("%w yet: a thinking level", tool.ErrCannot)
	}
	service, err := serviceAt(cmp.Or(t.Address, address), cmp.Or(asked.Model, Model), time.Now())
	if err != nil {
		return nil, err
	}
	if asked.APIKey == nil || asked.APIKey() == "" {
		return nil, errors.New("Kimi needs a key of Moonshot AI")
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
	for _, place := range t.theirSettings() {
		if something(place) {
			return nil, errors.New("this computer has settings of a company for Kimi, and they would count more than ours")
		}
	}
	for _, name := range []string{".kimi-code", ".agents"} {
		if _, err := os.Lstat(filepath.Join(asked.Copy, name)); !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("this project has settings for Kimi (%s). Agents can't work with that yet", name)
		}
	}
	sandbox, err := t.finder().Program(context.Background())
	if errors.Is(err, srt.ErrMissing) {
		return nil, errNoSandbox
	}
	if err != nil {
		return nil, err
	}
	local, err := area.Find(home)
	if err != nil {
		return nil, err
	}
	var node string
	protects := []string{sandbox}
	if local != nil {
		if node, err = t.Find("node"); err != nil {
			return nil, errNoSandbox // it needs Node itself
		}
		protects = append(protects, node, t.libraryOf(sandbox))
	}
	job := work{Job: asked, folders: folders{all: tool.Spelled(t.Home)}, service: service}
	if err := job.check(home, protects...); err != nil {
		return nil, err
	}
	job.Job, home = job.Spelled(), tool.Spelled(home)
	job.one = filepath.Join(job.all, filepath.Base(job.Run))
	if job.GoesOn {
		if job.one = folderOf(job.all, job.Session); job.one == "" {
			return nil, errors.New("Kimi doesn't have this session any more")
		}
	}

	listen := t.listen
	if listen == nil {
		listen = net.Listen
	}
	listener, err := listen("tcp", net.JoinHostPort(relay.Host(), "0"))
	if err != nil {
		return nil, err
	}
	between := relay.Start(listener, service, asked.APIKey, job.Budget)
	defer func() {
		if err != nil {
			between.Close(0)
		}
	}()
	job.Secrets = append(job.Secrets[:len(job.Secrets):len(job.Secrets)], between.Word)
	settings, err := job.write(home, between)
	if err != nil {
		return nil, err
	}
	env := append(environment(os.Getenv, job.folders, job.Temp),
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(job.Copy)) // the copy has no .git, and Git would look further up
	started := job.Job
	arguments := []string{"--settings", settings, job.Program, "acp"}
	if started.Program = sandbox; local != nil {
		started.Program = node
		if arguments, err = job.besideLocal(*local, t.libraryOf(sandbox), settings); err != nil {
			return nil, err
		}
	}
	return tool.Launch(t, started, area.Ours, home, arguments, env, &language{job: job, relay: between})
}

// besideLocal returns the arguments for Node that start Kimi beside a Workngn on this computer.
func (job work) besideLocal(local area.Local, library, settings string) ([]string, error) {
	arguments, err := srt.Beside(local, library, settings, job.Folder, job.Program, "acp")
	if errors.Is(err, srt.ErrMissing) {
		err = errNoSandbox
	}
	return arguments, err
}

func (t Tool) libraryOf(sandbox string) string {
	if t.library != "" {
		return t.library
	}
	return srt.LibraryOf(sandbox)
}

// remember notes which session lies in this folder, so that a later run can go on with it.
func (job work) remember(session string) error {
	return os.WriteFile(filepath.Join(job.one, sessionFile), []byte(session), 0o600)
}

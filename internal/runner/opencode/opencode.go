// Package opencode is OpenCode as one of the coding tools, see the package tool. It is the only place that knows
// how OpenCode is started and what it writes. We talk to "opencode acp", in lines of JSON.
//
// OpenCode has no protection of its own. So it runs inside Sandbox Runtime, another program, and it reaches the
// AI service only through our relay, which keeps the key and counts the cost.
//
// No release may start it, see tool.OpenCodeIsOn. The two real programs were tried with a pretend AI service only. The program
// tryreal does that again for a new version, see docs/architecture.md.
package opencode

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"workbench/internal/prices"
	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/relay"
	"workbench/internal/runner/tool"
)

// Only these versions are accepted, not even newer ones: another version could protect less, or say something
// else. A new one comes here after it was tried.
const (
	Version        = "2.6.7"
	SandboxVersion = "0.0.84"
)

// Tool is OpenCode on this computer.
type Tool struct {
	Helper []string                          // as in tool.Job
	Find   func(name string) (string, error) // finds a program, and returns exec.ErrNotFound if it isn't there
	// Home is a folder of ours for OpenCode. Each session has its own folder in it, with its settings and what
	// was said.
	Home string
	// Address is the AI service, and Model the one for agents without a model of their own. The person sets both
	// on this computer, and no server knows them. See relay.ServiceFor for what can be here.
	Address string
	Model   string
	// Companies are the addresses that get a key. Nil means the real ones. Only a test uses others.
	Companies map[string]prices.Company

	library string                                              // the one of Sandbox Runtime. Empty means the real one
	managed []string                                            // where a company keeps settings for this computer. Nil means the usual places
	listen  func(network, address string) (net.Listener, error) // nil means net.Listen
}

// Company says whose key a run needs. It's empty for a program on this computer.
func (t Tool) Company() prices.Company { return t.known()[strings.TrimRight(t.Address, "/")] }

func (t Tool) known() map[string]prices.Company {
	if t.Companies != nil {
		return t.Companies
	}
	return companies
}

func (Tool) Name() tool.Name { return tool.OpenCode }

func (Tool) ProjectFiles() []string { return []string{"AGENTS.md"} }

func (Tool) Can() tool.Can {
	return tool.Can{CommandList: true, OneCommand: true, Cost: tool.Estimated}
}

func (t Tool) Remembers(session string) bool { return folderOf(t.Home, session) != "" }

// Look asks both programs only for their version, so it can't know if a key works.
func (t Tool) Look(ctx context.Context) tool.Found {
	switch err := system(); {
	case errors.Is(err, process.ErrNotHere):
		return tool.Found{State: tool.Unsupported}
	case err != nil:
		return tool.Found{State: tool.NeedsPackages, Detail: err.Error()}
	}
	path, err := t.Find("opencode")
	if errors.Is(err, exec.ErrNotFound) {
		return tool.Found{State: tool.Missing}
	}
	if err != nil {
		return tool.Found{State: tool.Unclear}
	}
	version, err := t.version(ctx, path)
	switch {
	case err != nil:
		return tool.Found{State: tool.Unclear}
	case tool.Older(version, Version):
		return tool.Found{State: tool.TooOld, Version: version}
	case version != Version:
		return tool.Found{State: tool.Unclear, Version: version, Detail: "Agents work only with OpenCode " + Version + "."}
	}
	if _, err := t.sandbox(ctx); err != nil {
		return tool.Found{State: tool.NeedsPackages, Version: version, Detail: errNoSandbox.Error()}
	}
	return tool.Found{State: tool.Ready, Version: version}
}

// system says what is missing for the sandbox. Without it, no agent runs.
func system() error {
	switch runtime.GOOS {
	case "darwin":
		return nil
	case "linux":
		for program, name := range map[string]string{"bwrap": "bubblewrap", "socat": "socat", "rg": "ripgrep"} {
			if _, err := exec.LookPath(program); err != nil {
				return fmt.Errorf("agents need the system package %s. Install it and try again", name)
			}
		}
		return nil
	}
	return process.ErrNotHere
}

var errNoSandbox = errors.New("OpenCode has no protection of its own. It needs the program Sandbox Runtime, version " + SandboxVersion)

var versionText = regexp.MustCompile(`^(?:opencode )?v?(\d+\.\d+\.\d+)\s*$`)

// version asks one of the programs. It gets an empty home folder, which is gone afterwards.
func (t Tool) version(ctx context.Context, path string) (string, error) {
	if err := tool.OnlyPretend(path); err != nil {
		return "", err
	}
	empty, err := os.MkdirTemp("", "workbench-version-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(empty)
	out, err := programs.Ask(ctx, t.Helper, environment(os.Getenv, folders{all: empty}, empty), path, "--version")
	if err != nil {
		return "", err
	}
	found := versionText.FindStringSubmatch(out)
	if found == nil {
		return "", errors.New("this isn't a version")
	}
	return found[1], nil
}

// sandbox finds Sandbox Runtime. Any other version doesn't count, because we couldn't know if it protects.
func (t Tool) sandbox(ctx context.Context) (string, error) {
	path, err := t.Find("srt")
	if err != nil {
		return "", errNoSandbox
	}
	if err := tool.OnlyPretend(path); err != nil {
		return "", err
	}
	if version, err := t.version(ctx, path); err != nil || version != SandboxVersion {
		return "", errNoSandbox
	}
	return path, nil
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

// theirSettings are the places of settings that come before ours, whatever we say. home is the person's.
func (t Tool) theirSettings(home string) []string {
	if t.managed != nil {
		return t.managed
	}
	if runtime.GOOS == "darwin" {
		const all = "/Library/Managed Preferences"
		places := []string{"/Library/Application Support/opencode", all + "/ai.opencode.managed.plist", filepath.Join(all, filepath.Base(home), "ai.opencode.managed.plist")}
		if me, err := user.Current(); err == nil { // the home folder can have another name
			places = append(places, filepath.Join(all, me.Username, "ai.opencode.managed.plist"))
		}
		return places
	}
	return []string{"/etc/opencode"}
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
	if err := errors.Join(system(), tool.OnlyPretend(asked.Program)); err != nil {
		return nil, err
	}
	if asked.Skills != "" {
		return nil, fmt.Errorf("%w yet: skills", tool.ErrCannot)
	}
	if asked.Level != "" {
		return nil, fmt.Errorf("%w yet: a thinking level", tool.ErrCannot)
	}
	service, err := relay.ServiceFor(t.Address, cmp.Or(asked.Model, t.Model), t.known(), time.Now())
	if err != nil {
		return nil, err
	}
	var key func() string
	if !service.Free { // a program on this computer never gets the key
		if key = asked.APIKey; key == nil || key() == "" {
			return nil, errors.New("OpenCode needs a key for this AI service")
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
	for _, place := range t.theirSettings(home) {
		if something(place) {
			return nil, errors.New("this computer has settings of a company for OpenCode, and they would count more than ours")
		}
	}
	for _, name := range []string{"opencode.json", "opencode.jsonc", ".opencode"} {
		if _, err := os.Lstat(filepath.Join(asked.Copy, name)); !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("this project has settings for OpenCode (%s). Agents can't work with that yet", name)
		}
	}
	sandbox, err := t.sandbox(context.Background())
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
			return nil, errors.New("OpenCode doesn't have this session any more")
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
	between := relay.Start(listener, service, key, job.Budget)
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
	env := append(environment(os.Getenv, job.folders, job.Temp), "OPENCODE_CONFIG_CONTENT="+string(asJSON(job.config(between))),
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

//go:embed area.mjs
var areaScript []byte

// besideLocal returns the arguments for Node that start OpenCode beside a Workngn on this computer. The script
// is in our own folder, where no agent can change it.
func (job work) besideLocal(local area.Local, library, settings string) ([]string, error) {
	if _, err := os.Stat(library); err != nil {
		return nil, errNoSandbox
	}
	script := filepath.Join(job.Folder, "area.mjs")
	if err := os.WriteFile(script, areaScript, 0o600); err != nil {
		return nil, err
	}
	return []string{script, library, settings, string(asJSON(local.PortRules())), string(asJSON(local.Probe())), job.Program, "acp"}, nil
}

// libraryOf returns the part of Sandbox Runtime that other programs can use. It lies beside its program.
func (t Tool) libraryOf(sandbox string) string {
	if t.library != "" {
		return t.library
	}
	return filepath.Join(filepath.Dir(tool.Spelled(sandbox)), "index.js")
}

// write makes the folders of a session, and the file for the sandbox in our own folder.
func (job work) write(home string, between *relay.Relay) (settings string, err error) {
	// Anew before each run, so nothing that an earlier one may have left there counts.
	if err := errors.Join(os.RemoveAll(job.settings()), os.MkdirAll(job.settings(), 0o700), os.MkdirAll(job.memory(), 0o700)); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(job.settings(), "AGENTS.md"), []byte(job.instructions()), 0o600); err != nil {
		return "", err
	}
	settings = filepath.Join(job.Folder, "sandbox.json")
	return settings, os.WriteFile(settings, asJSON(job.sandbox(home, between.Place())), 0o600)
}

// remember notes which session lies in this folder, so that a later run can go on with it.
func (job work) remember(session string) error {
	return os.WriteFile(filepath.Join(job.one, sessionFile), []byte(session), 0o600)
}

// instructions are ours. OpenCode loads them as the person's own rules for all projects.
func (job work) instructions() string {
	text := strings.TrimSpace(job.Instructions)
	if job.Once != "" {
		return text + "\n\nIn this session you can read files and run exactly this command, once: " + job.Once + "\n"
	}
	return text + "\n\nYou can run only these commands. Everything else is refused: " + strings.Join(job.commands(), ", ") + "\n"
}

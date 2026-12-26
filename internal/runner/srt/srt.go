// Package srt puts a coding tool without any protection of its own inside Sandbox Runtime, another program. What the
// tool and its commands can reach is decided here, for every tool in the same way.
package srt

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"

	"workbench/internal/runner/process"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/tool"
)

// Version is the only one that counts, because we couldn't know if another one protects.
const Version = "0.0.84"

// ErrMissing says that it isn't there in this version.
var ErrMissing = errors.New("it needs the program Sandbox Runtime, version " + Version)

// System says what is missing for the sandbox. Without it, no agent runs.
func System() error {
	switch runtime.GOOS {
	case "darwin":
		return nil
	case "linux":
		for program, name := range map[string]string{"bwrap": "bubblewrap", "socat": "socat", "rg": "ripgrep"} {
			if _, err := exec.LookPath(program); err != nil {
				return fmt.Errorf("agents need the system package %s. Install it and try again", name)
			}
		}
		return programs.Bubblewrap()
	}
	return process.ErrNotHere
}

// Finder knows how to look for programs, and what they get when they are asked for their version.
type Finder struct {
	Helper      []string                                            // as in tool.Job
	Find        func(name string) (string, error)                   // returns exec.ErrNotFound if it isn't there
	Environment func(get func(string) string, home string) []string // home is an empty folder, which is gone afterwards
}

// Version asks a program for its version. said finds it in the answer.
func (f Finder) Version(ctx context.Context, path string, said *regexp.Regexp) (string, error) {
	if err := tool.OnlyPretend(path); err != nil {
		return "", err
	}
	empty, err := os.MkdirTemp("", "workbench-version-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(empty)
	out, err := programs.Ask(ctx, f.Helper, f.Environment(os.Getenv, empty), path, "--version")
	if err != nil {
		return "", err
	}
	found := said.FindStringSubmatch(out)
	if found == nil {
		return "", errors.New("this isn't a version")
	}
	return found[1], nil
}

var versionText = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)\s*$`)

// Program finds Sandbox Runtime, or returns ErrMissing.
func (f Finder) Program(ctx context.Context) (string, error) {
	path, err := f.Find("srt")
	if err != nil {
		return "", ErrMissing
	}
	if err := tool.OnlyPretend(path); err != nil {
		return "", err
	}
	if version, err := f.Version(ctx, path, versionText); err != nil || version != Version {
		return "", ErrMissing
	}
	return path, nil
}

// Open is what stands open. Everything else is closed.
type Open struct {
	Write []string // folders, also for reading
	Read  []string // files and folders in the home folder. Outside of it, everything can be read
	// Shut stays closed whatever is open around it, and Fixed can't be changed.
	Shut, Fixed []string
	Websites    []string
	Relay       string   // our own address, see the package relay
	Sockets     []string // of our own programs. Commands reach them too
	// AllPorts is for a tool that talks to a second part of itself over a port that the system chooses. On a Mac, that
	// can only be allowed for all ports together, see docs/architecture.md. Without it, only the relay's port is open.
	AllPorts bool
}

// Settings are the settings of Sandbox Runtime. For writing and the network, only what is named is open.
func Settings(home string, open Open) map[string]any {
	type table = map[string]any
	websites := append([]string{}, open.Websites...)
	if runtime.GOOS != "darwin" { // see relay.Host
		websites = append(websites, open.Relay)
	}
	network := table{
		"allowedDomains": websites, "deniedDomains": []string{}, "strictAllowlist": true, "allowUnixSockets": append([]string{}, open.Sockets...), "allowAllUnixSockets": false,
		"allowLocalBinding": open.AllPorts && runtime.GOOS == "darwin",
	}
	if _, port, err := net.SplitHostPort(open.Relay); err == nil && !open.AllPorts && runtime.GOOS == "darwin" {
		if number, err := strconv.Atoi(port); err == nil {
			network["allowLocalPorts"] = []int{number}
		}
	}
	return table{
		"network": network,
		"filesystem": table{
			// What is allowed by name comes first, and what is closed inside of that stays closed.
			"denyRead":  tool.BothWays(slices.Concat([]string{home}, open.Shut, tool.Shared())),
			"allowRead": slices.Concat(open.Write, open.Read),
			// The last one is a folder of Sandbox Runtime that all programs would share.
			"allowWrite": open.Write, "denyWrite": slices.Concat(open.Fixed, tool.BothWays([]string{"/tmp/claude"})),
		},
		"enableWeakerNestedSandbox": false, "enableWeakerNetworkIsolation": false, "allowAppleEvents": false,
	}
}

// Git is the folder that no agent reads or changes in its copy.
func Git(project string) string { return filepath.Join(project, ".git") }

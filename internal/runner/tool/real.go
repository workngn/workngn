package tool

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// may says what a program can start: "start-real", or the path of a pretend tool. It's empty unless the
// program was built with a value, so what a browser test builds can't start a real one:
//
//	go build -ldflags "-X workbench/internal/runner/tool.may=start-real" ./cmd/runner
var may string

const anything = "start-real"

// codex is "on" if this program may also work with Codex. No release has it: the owner of Workngn decides
// after the first real runs, see docs/architecture.md. This is the only switch. Without it, a computer
// says that it can't work with Codex, and so the page doesn't offer it and the server refuses it:
//
//	go build -ldflags "-X workbench/internal/runner/tool.codex=on" ./cmd/runner
var codex string

// CodexIsOn says whether this program may work with Codex.
func CodexIsOn() bool { return codex == "on" }

// openCode is the same switch for OpenCode, and no release has it either:
//
//	go build -ldflags "-X workbench/internal/runner/tool.openCode=on" ./cmd/runner
var openCode string

// OpenCodeIsOn says whether this program may work with OpenCode.
func OpenCodeIsOn() bool { return openCode == "on" }

// kimi is the same switch for Kimi, and no release has it either.
//
//	go build -ldflags "-X workbench/internal/runner/tool.kimi=on" ./cmd/runner
var kimi string

// KimiIsOn says whether this program may work with Kimi.
func KimiIsOn() bool { return kimi == "on" }

// Pretend returns the pretend tool that this program was built for, or nothing.
func Pretend() string {
	if may == anything {
		return ""
	}
	return may
}

// IsReal says whether this program may start real tools. Any other one also has no reason to reach an AI company.
func IsReal() bool { return may == anything && !testing.Testing() }

// AllowReal is for a program that a person starts by hand, after their own yes. In a test of Go, it
// changes nothing.
func AllowReal() { may = anything }

// OnlyPretend refuses to start a real tool, except in a program that was built for it. A test of Go can
// start only itself, whatever else is set. Launch asks this by itself. Whoever starts a tool in another
// way, such as for its version, must ask before.
func OnlyPretend(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("the path of a coding tool must be absolute")
	}
	allowed := may
	if testing.Testing() {
		self, err := os.Executable()
		if err != nil {
			return ErrNotTheRealOne
		}
		allowed = self
	} else if may == anything {
		return nil
	}
	one, err1 := os.Stat(path)
	two, err2 := os.Stat(allowed)
	if err1 != nil || err2 != nil || !os.SameFile(one, two) {
		return ErrNotTheRealOne
	}
	return nil
}

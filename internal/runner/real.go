package runner

import (
	"context"
	"errors"

	"workbench/internal/runner/claude"
	"workbench/internal/runner/codex"
	"workbench/internal/runner/tool"
)

// What the real Claude Code may do besides working on a ticket. Each stays closed until real runs have shown that it holds,
// see claude/firstruns/README.md. Only these three lines open them, and the pretend Claude Code never asks them.
const (
	triedBeside    = false // work beside a Workngn on the same computer
	triedWorkspace = false // our tools for the workspace, and with them the connected ones
	triedAnswers   = false // answers to questions in a channel
)

// programFor returns the program that a run starts: the pretend one that this runner was built for, or the real Claude
// Code. That is looked for right before each run, and its version is checked, because the person can update or remove it.
func (r *Runner) programFor(ctx context.Context, coding tool.Tool, pretend string) (string, error) {
	if !r.real {
		return pretend, nil
	}
	if c, ok := coding.(codex.Tool); ok && r.codexOn && c.ChatGPT && !r.besideOwn() {
		return c.Program(ctx)
	}
	real, ok := coding.(claude.Tool)
	if !ok {
		return "", errors.New("this version of the runner can only start Claude Code")
	}
	return real.Program(ctx)
}

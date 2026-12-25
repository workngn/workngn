package runner

import (
	"errors"
	"strings"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// codingOf is the tool that a run works with. An older server doesn't name it.
func codingOf(run api.RunForRunner) api.CodingTool {
	if run.Tool == nil {
		return api.ToolClaude
	}
	return *run.Tool
}

// codingTools are those that this program may start. The server hands out no run for another one.
func (r *Runner) codingTools() []api.CodingTool {
	if r.codexOn {
		return []api.CodingTool{api.ToolClaude, api.ToolCodex}
	}
	return []api.CodingTool{api.ToolClaude}
}

// codingFor returns the tool of a run, if this program can start it and the computer's owner allows it in the
// project's folder. The server is asked for neither. This is looked at before each start, also when a run goes on.
func (r *Runner) codingFor(run api.RunForRunner, chosen rules) (tool.Tool, error) {
	switch name := codingOf(run); {
	case name == api.ToolClaude:
		return r.claude(), nil
	case name != api.ToolCodex || !r.codexOn:
		return nil, errors.New("this version of the runner can't work with the agent's coding tool")
	case !chosen.Codex:
		prefix, _, _ := strings.Cut(run.Ticket, "-")
		return nil, errors.New("the owner of this computer hasn't allowed Codex for this project. To allow it, type there: workbench-runner rules " + prefix + " --change")
	}
	return r.codex(), nil
}

// madeUpKey is all that the pretend Codex gets. The person's own key is one of Anthropic, so it must never go to
// OpenAI. Before the real Codex can start, a computer must be able to keep a second key.
const madeUpKey = "pretend-key-that-opens-nothing"

// keyFor returns the key that a coding tool gets, or nil.
func (r *Runner) keyFor(coding tool.Tool) func() string {
	if coding.Name() != tool.Codex {
		return nil
	}
	r.usedKeys.add(madeUpKey) // so it's hidden and looked for everywhere, as a real one
	return func() string { return madeUpKey }
}

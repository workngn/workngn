package runner

import (
	"context"
	"errors"
	"slices"
	"strings"

	"workbench/internal/api"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/area"
	"workbench/internal/runner/claude"
	"workbench/internal/runner/codex"
	"workbench/internal/runner/kimi"
	"workbench/internal/runner/opencode"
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
	all := []api.CodingTool{api.ToolClaude}
	if r.codexOn {
		all = append(all, api.ToolCodex)
	}
	if r.openCodeOn {
		all = append(all, api.ToolOpenCode)
	}
	if r.kimiOn {
		all = append(all, api.ToolKimi)
	}
	return all
}

// besideOwn says whether there is a Workngn on this same computer, or whether we can't tell. Beside one, only
// the tools start that work in an area of ours, see besideOwnToo.
func (r *Runner) besideOwn() bool {
	local, err := area.Find(r.home)
	return local != nil || err != nil
}

// besideOwnToo says whether we have an area for a tool, which keeps it away from a Workngn on this same computer.
func (r *Runner) besideOwnToo(name api.CodingTool) bool {
	return name == api.ToolClaude && (triedBeside || !r.real) || name == api.ToolOpenCode || name == api.ToolKimi
}

// startsHere are the coding tools that can start on this computer now. A Workngn can come and go meanwhile.
func (r *Runner) startsHere() []api.CodingTool {
	all := r.codingTools()
	if r.besideOwn() {
		all = slices.DeleteFunc(all, func(one api.CodingTool) bool { return !r.besideOwnToo(one) })
	}
	return all
}

// codingFor returns the tool of a run, if this program can start it and the computer's owner allows it in the
// project's folder. The owner must have connected it too, see mayUse. The server is asked for none of this. It's looked
// at before each start, also when a run goes on.
func (r *Runner) codingFor(run api.RunForRunner, chosen rules) (tool.Tool, error) {
	var coding tool.Tool
	allowed, noService := false, false
	name := codingOf(run)
	if slices.Contains(r.codingTools(), name) {
		if err := r.mayUse(name); err != nil {
			return nil, err
		}
	}
	switch {
	case name == api.ToolClaude:
		return r.claude(), nil
	case name == api.ToolCodex && r.codexOn:
		coding, allowed = r.codex(), chosen.Codex
		if r.real && allowed {
			if r.besideOwn() {
				return nil, area.ErrOpen
			}
			id, connection, err := r.codexIDs(run.Ticket)
			if err != nil {
				return nil, err
			}
			c := coding.(codex.Tool)
			c.ChatGPT, c.LoginID, c.Connection = true, id, connection
			coding = c
		}
	case name == api.ToolOpenCode && r.openCodeOn:
		service, err := r.openCodeAI()
		if err != nil {
			return nil, err
		}
		coding, allowed = r.openCode(service), chosen.OpenCode
		noService = service == (aiService{})
	case name == api.ToolKimi && r.kimiOn:
		coding, allowed = r.kimi(), chosen.Kimi
	default:
		return nil, errors.New("this version of the runner can't work with the agent's coding tool")
	}
	if !allowed {
		prefix, _, _ := strings.Cut(run.Ticket, "-")
		return nil, errors.New("the owner of this computer hasn't allowed " + coding.Name().Title() + " for this project. To allow it, type there: " + ProgramName() + " rules " + prefix + " --change")
	}
	if noService {
		return nil, noAIService()
	}
	return coding, nil
}

// noAIService names the runner, which has another name in Beta and Canary.
func noAIService() error {
	return errors.New("the owner of this computer hasn't chosen an AI service for OpenCode yet. To choose one, type there: " + ProgramName() + " opencode <address> <model>")
}

// madeUpKey is all that the pretend Codex gets. The person's own key is one of Anthropic, so it must never go to
// OpenAI. The key in company_key.go is only for OpenCode so far.
const madeUpKey = "pretend-key-that-opens-nothing"

// noKey is why a run with Claude Code has no key.
type noKey struct{ error }

// keyForClaude returns the key for a run. A program for tests, which can't reach the company, takes one that
// opens nothing.
func (r *Runner) keyForClaude(ctx context.Context) (string, error) {
	if r.keys == nil && !r.real {
		r.usedKeys.add(madeUpKey)
		return madeUpKey, nil
	}
	key, err := r.APIKey(ctx)
	switch {
	case errors.Is(err, apikey.ErrNoPlace):
		return "", noKey{errNoPlace}
	case errors.Is(err, apikey.ErrNoKey):
		return "", noKey{errors.New("there is no API key for Claude Code yet. To save one, run: " + ProgramName() + " key")}
	}
	return key, err
}

// keyFor returns the key that a run with this tool needs, or nil. A company gets only a key of its own, and a program on
// this computer gets none. Without the right key, nothing starts.
func (r *Runner) keyFor(ctx context.Context, coding tool.Tool) (func() string, error) {
	key := ""
	switch coding := coding.(type) {
	case codex.Tool:
		if coding.ChatGPT {
			return nil, nil
		}
		key = madeUpKey
		r.usedKeys.add(key) // so it's hidden and looked for everywhere, as a real one
	case opencode.Tool:
		company := coding.Company()
		if company == "" {
			return nil, nil
		}
		var err error
		if key, err = r.keyOf(ctx, company); err != nil {
			return nil, err
		}
	case kimi.Tool:
		var err error
		if key, err = r.keyForKimi(ctx); err != nil {
			return nil, err
		}
	case claude.Tool:
		if !r.real && !r.besideOwn() { // the pretend one needs it only in our area
			return nil, nil
		}
		var err error
		if key, err = r.keyForClaude(ctx); err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	return func() string { return key }, nil
}

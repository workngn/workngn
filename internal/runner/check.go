package runner

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/claude"
	"workbench/internal/runner/codex"
	"workbench/internal/runner/kimi"
	"workbench/internal/runner/opencode"
	"workbench/internal/runner/process"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/tool"
)

// Agents need Git and a coding tool on this computer, for now Claude Code. The runner looks when it
// goes online and when the owner asks for it on the page. The server gets a few fixed words and a version,
// nothing else. A run never relies on this answer, and checks everything itself.

// HelperCommand makes our own program the helper that looks after another one. People never type it.
const HelperCommand = "run-helper"

// Helper is what our own program does after HelperCommand.
func Helper() int { return process.Helper() }

// The shortest time between two checks. Whoever asks earlier waits for the rest of it.
const checkPause = 5 * time.Second

// lookForTools finds out which programs are there. What doesn't work is unknown, and never ready.
func (r *Runner) lookForTools(ctx context.Context) api.RunnerTools {
	found := api.RunnerTools{Git: api.GitUnknown}
	switch version, tooOld, err := programs.Git(ctx, r.Helper, r.find); {
	case err == nil && tooOld:
		found.Git, found.GitVersion = api.GitTooOld, version
	case err == nil:
		found.Git = api.GitReady
	case errors.Is(err, exec.ErrNotFound):
		found.Git = api.GitMissing
	}
	found.Tools = []api.ToolOnComputer{r.lookForClaude(ctx), r.lookForCodex(ctx), r.lookForOpenCode(ctx)}
	if r.kimiOn { // otherwise only the person hears of it, see otherPrograms. An older server also knows no Kimi
		found.Tools = append(found.Tools, r.lookForKimi(ctx))
	}
	return found
}

// toolsForServer also says what the owner has connected.
func (r *Runner) toolsForServer(ctx context.Context) api.RunnerTools {
	found := r.lookForTools(ctx)
	chosen, _ := r.connectedTools() // if it can't be read, no agent starts, so none is connected
	for i := range found.Tools {
		found.Tools[i].Connected = new(chosen.has(found.Tools[i].Tool))
	}
	return found
}

func (r *Runner) lookForClaude(ctx context.Context) api.ToolOnComputer {
	found := api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolUnknown, Key: r.hasKey(ctx)}
	looked := r.claude().Look(ctx)
	found.State, found.Version = api.ToolState(looked.State), looked.Version // the same words
	if found.State == api.ToolReady && r.real && r.keys == nil {
		found.State, found.Version = api.ToolFound, "" // it needs a key, and this version can't keep one here
	}
	return found
}

func (r *Runner) lookForCodex(ctx context.Context) api.ToolOnComputer {
	if !r.codexOn {
		return r.onlyFind(api.ToolCodex)
	}
	looked := r.codex().Look(ctx)
	return r.unlessBeside(api.ToolOnComputer{Tool: api.ToolCodex, State: api.ToolState(looked.State), Version: looked.Version, Key: api.KeyUnsupported})
}

// unlessBeside says "found" of a tool that works, but can't start beside a Workngn on this same computer. So people
// learn it before they start an agent.
func (r *Runner) unlessBeside(one api.ToolOnComputer) api.ToolOnComputer {
	if one.State == api.ToolReady && r.besideOwn() {
		one.State, one.Version = api.ToolFound, "" // the server takes no version with this state
	}
	return one
}

// cantUse is why a tool that is there can't be used.
func (r *Runner) cantUse(name api.CodingTool) string {
	if name == api.ToolClaude && r.real && r.keys == nil {
		return "Agents can't use Claude Code yet, because " + errNoPlace.text + "."
	}
	if name == api.ToolClaude && r.real && r.besideOwnToo(name) && r.besideOwn() {
		return "Agents can't use Claude Code on this computer, because it has a Workngn of its own, and your company has settings for Claude Code that would count more than ours."
	}
	if slices.Contains(r.codingTools(), name) && !r.besideOwnToo(name) && r.besideOwn() {
		return "Agents can't use " + titleOf(name) + " on this computer yet, because it has a Workngn of its own, and nothing would keep " + titleOf(name) + " away from its messages."
	}
	return "This version can't use " + titleOf(name) + " yet."
}

// morePrograms says what Claude Code needs besides itself, and what to do about it.
func (r *Runner) morePrograms() string { return moreWords(r.besideOwn(), claude.System()) }

// moreWords tells nobody to install what is there already: bubblewrap can be installed, and the system stops it.
func moreWords(beside bool, system error) string {
	all := "Agents need the system packages bubblewrap and socat. Install them."
	switch {
	case beside:
		all = claude.MorePrograms + " Install them."
	case errors.Is(system, programs.ErrBlocked):
		all = Sentence(system)
	}
	return all + " Then check again."
}

// lookForOpenCode says that it's ready only if there is also somebody who answers it.
func (r *Runner) lookForOpenCode(ctx context.Context) api.ToolOnComputer {
	service, err := r.openCodeAI()
	if !r.openCodeOn || err != nil || service == (aiService{}) || !r.hasKeyFor(ctx, service) {
		return r.onlyFind(api.ToolOpenCode)
	}
	looked := r.openCode(service).Look(ctx)
	found := api.ToolOnComputer{Tool: api.ToolOpenCode, State: api.ToolState(looked.State), Key: api.KeyUnsupported}
	if looked.State == tool.Ready || looked.State == tool.TooOld { // the server takes no version with another state
		found.Version = looked.Version
	}
	return found
}

// lookForKimi says that it's ready only if there is also a key for it.
func (r *Runner) lookForKimi(ctx context.Context) api.ToolOnComputer {
	if !r.hasKimiKey(ctx) {
		return r.onlyFind(api.ToolKimi)
	}
	looked := r.kimi().Look(ctx)
	found := api.ToolOnComputer{Tool: api.ToolKimi, State: api.ToolState(looked.State), Key: api.KeyUnsupported}
	if looked.State == tool.Ready || looked.State == tool.TooOld {
		found.Version = looked.Version
	}
	return found
}

// kimi keeps its sessions in our own folder too.
func (r *Runner) kimi() kimi.Tool {
	return kimi.Tool{Helper: r.Helper, Find: r.find, Home: r.kimiFolder(), Address: r.kimiAddress}
}

func (r *Runner) kimiFolder() string { return filepath.Join(r.store.folder, "kimi") }

// openCode keeps its sessions in our own folder too.
func (r *Runner) openCode(service aiService) opencode.Tool {
	return opencode.Tool{Companies: r.companies, Helper: r.Helper, Find: r.find, Home: r.openCodeFolder(), Address: service.Address, Model: service.Model}
}

func (r *Runner) openCodeFolder() string { return filepath.Join(r.store.folder, "opencode") }

// codex keeps its sessions in our own folder, which no agent can open.
func (r *Runner) codex() tool.Tool {
	return codex.Tool{Helper: r.Helper, Find: r.find, Home: r.codexFolder()}
}

func (r *Runner) codexFolder() string { return filepath.Join(r.store.folder, "codex") }

func (r *Runner) claude() tool.Tool {
	return claude.Tool{Helper: r.Helper, Find: r.find, Home: filepath.Join(r.store.folder, "claude"),
		KeyForAll: r.real, NotBeside: !r.besideOwnToo(api.ToolClaude), NoWorkspace: r.real && !triedWorkspace}
}

// onlyFind says if a tool is there that we can't work with yet. We don't start it, not even for its version.
func (r *Runner) onlyFind(name api.CodingTool) api.ToolOnComputer {
	found := api.ToolOnComputer{Tool: name, State: api.ToolFound, Key: api.KeyUnsupported}
	if _, err := r.find(string(name)); errors.Is(err, exec.ErrNotFound) {
		found.State = api.ToolMissing
	} else if err != nil {
		found.State = api.ToolUnknown
	}
	return found
}

// claudeIn is what was found out about Claude Code.
func claudeIn(found api.RunnerTools) api.ToolOnComputer {
	for _, one := range found.Tools {
		if one.Tool == api.ToolClaude {
			return one
		}
	}
	return api.ToolOnComputer{Tool: api.ToolClaude, State: api.ToolUnknown, Key: api.KeyUnknown}
}

// whatToDo says what is wrong and what helps. It's empty if both programs are there.
func (r *Runner) whatToDo(found api.RunnerTools) (all []string) {
	switch found.Git {
	case api.GitReady:
	case api.GitMissing:
		all = append(all, "Git isn't installed. Install it from https://git-scm.com, then check again.")
	case api.GitTooOld:
		all = append(all, "Git "+found.GitVersion+" is too old. Update it to "+programs.OldestGit+" or newer, then check again.")
	default:
		all = append(all, "Git couldn't be checked, so we don't know whether it works. Check again.")
	}
	switch one := claudeIn(found); one.State {
	case api.ToolReady:
	case api.ToolMissing:
		all = append(all, "Claude Code wasn't found. Install it from https://code.claude.com/docs/en/setup, then check again.")
	case api.ToolTooOld:
		all = append(all, "Claude Code "+one.Version+" is too old. Update it to "+claude.OldestVersion+" or newer, then check again.")
	case api.ToolNeedsPackages:
		all = append(all, r.morePrograms())
	case api.ToolFound: // checking again never helps
		all = append(all, r.cantUse(api.ToolClaude))
	case api.ToolUnsupported:
		return []string{"Agents can't work on this system yet, only on macOS and Linux."}
	default:
		all = append(all, "Claude Code couldn't be checked, so we don't know whether it works. Check again, or start it once in a terminal.")
	}
	return all
}

// Check says whether the programs for agents are there. It works without a connection too, and tells
// the server nothing.
func (r *Runner) Check(ctx context.Context) error {
	found := r.lookForTools(ctx)
	if ctx.Err() != nil {
		return ending{"stopped", "the check was stopped. Run the command again to finish the check"}
	}
	advice, one := r.whatToDo(found), claudeIn(found)
	for _, line := range advice {
		r.say("%s\n", line)
	}
	if len(advice) == 0 {
		r.say("Git and Claude Code %s are installed.\n", one.Version)
	}
	others := append([]otherProgram{}, r.otherPrograms(found)...) // never null
	for _, other := range others {
		r.say("%s\n", other.Text)
	}
	chosen, err := r.connectedTools()
	noTool := err == nil && len(chosen.Tools) == 0 && one.State == api.ToolReady
	if noTool {
		r.say("No coding tool is connected yet, so agents can't start. To connect one, run: %s coding-tools connect\n", ProgramName())
	}
	switch one.Key { // the app has its own window for it
	case api.KeyMissing:
		r.say("There is no API key for Claude Code yet. To save one, run: %s key\n", ProgramName())
	case api.KeyUnknown:
		r.say("We couldn't check whether there is an API key for Claude Code. Check again.\n")
	}
	message := fields{"git": found.Git, "gitVersion": found.GitVersion, "claude": one.State, "version": one.Version, "key": one.Key, "text": strings.Join(advice, " "), "others": others, "noTool": noTool}
	if r.openCodeOn { // otherwise the app shows nothing about it
		message["openCode"] = r.openCodeForApp(ctx)
		message["openCodeKey"] = lookForKey(ctx, r.otherKeys)
	}
	if r.kimiOn { // the same
		message["kimiKey"] = r.stateOfKimiKey(ctx)
	}
	r.tell("tools", message)
	return nil
}

// keepTools looks for the programs whenever it is asked, and sends the answer. It is apart from the signs
// of life, as keepFolders is. If the server can't take the answer, only the sending is repeated.
func (r *Runner) keepTools(ctx context.Context, computer saved, ask <-chan struct{}) {
	server := r.serverAt(computer.Server, computer.Key)
	var again <-chan time.Time
	var found api.RunnerTools
	for {
		select {
		case <-ctx.Done():
			return
		case <-ask:
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(r.checked.Add(checkPause))):
			}
			found = r.toolsForServer(ctx)
			r.checked = time.Now()
			if ctx.Err() != nil {
				return // it was cut off, so it says nothing
			}
		case <-again:
		}
		again = nil
		if server.saveTools(ctx, found) != nil {
			again = time.After(r.Timing.Silence)
		}
	}
}

func (s server) saveTools(ctx context.Context, found api.RunnerTools) error {
	err := s.ask(ctx, "PUT", "/api/v1/runner/tools", found, 204, nil)
	says := func(one api.ToolOnComputer) bool { return one.Connected != nil }
	if slices.ContainsFunc(found.Tools, says) && refusedWith(err, api.InvalidRequest) { // an older server doesn't know what is connected
		found.Tools = slices.Clone(found.Tools)
		for i := range found.Tools {
			found.Tools[i].Connected = nil
		}
		err = s.ask(ctx, "PUT", "/api/v1/runner/tools", found, 204, nil)
	}
	if found.Git == api.GitTooOld && refusedWith(err, api.InvalidRequest) { // an even older one doesn't know this word
		found.Git, found.GitVersion = api.GitUnknown, ""
		err = s.ask(ctx, "PUT", "/api/v1/runner/tools", found, 204, nil)
	}
	return err
}

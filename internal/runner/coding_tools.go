package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/prices"
	"workbench/internal/runner/apikey"
	"workbench/internal/runner/kimi"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
)

// connectedTools are the coding tools that agents may use on this computer. Its owner chooses them here, for all
// projects, because each one means another company, key and price. An agent starts with no other.
type connectedTools struct {
	Tools []api.CodingTool `json:"tools"`
}

func (c connectedTools) has(name api.CodingTool) bool { return slices.Contains(c.Tools, name) }

func titleOf(name api.CodingTool) string { return tool.Name(name).Title() }

func codingProblem(problem string) error {
	return inTerminal{errors.New(problem), "To see the list, run: " + ProgramName() + " coding-tools."}
}

// toolNamed knows a coding tool by its short name or its title.
func toolNamed(word string) (api.CodingTool, error) {
	for _, name := range []api.CodingTool{api.ToolClaude, api.ToolCodex, api.ToolOpenCode, api.ToolKimi} {
		if strings.EqualFold(word, string(name)) || strings.EqualFold(word, titleOf(name)) {
			return name, nil
		}
	}
	return "", codingProblem("we don't know a coding tool with this name")
}

// connectedPath is beside the limits, and stays as long.
func (r *Runner) connectedPath() string {
	return filepath.Join(filepath.Dir(r.spending().limitsPath()), "coding-tools.json")
}

// connectedTools reads the choice anew each time, because another window can change it. Without one, nothing is
// connected, because nobody has said yes yet. If it can't be read, no agent starts.
func (r *Runner) connectedTools() (connectedTools, error) {
	text, err := os.ReadFile(r.connectedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return connectedTools{}, nil
	}
	var now connectedTools
	if err == nil {
		err = json.Unmarshal(text, &now)
	}
	if err == nil {
		for _, name := range now.Tools {
			if _, unknown := toolNamed(string(name)); unknown != nil {
				err = unknown
			}
		}
	}
	if err != nil {
		return connectedTools{}, fmt.Errorf("the file %s can't be read, so nobody knows which coding tools agents may use: %w. To start again with none, delete it", r.connectedPath(), err)
	}
	return now, nil
}

// changeConnected changes the choice as it is now, and not as it was when a question was asked.
func (r *Runner) changeConnected(ctx context.Context, change func(*connectedTools) error) error {
	unlock, err := r.store.lockFolders(ctx) // also makes the folder
	if err != nil {
		return err
	}
	defer unlock()
	now, err := r.connectedTools()
	if err != nil {
		return err
	}
	if err := change(&now); err != nil {
		return err
	}
	text, err := json.Marshal(now)
	if err != nil {
		return err
	}
	return replaceFile(r.connectedPath(), text)
}

// mayUse is asked before each start.
func (r *Runner) mayUse(name api.CodingTool) error {
	now, err := r.connectedTools()
	if err == nil && !now.has(name) {
		err = fmt.Errorf("the owner of this computer hasn't connected %s. To connect it, type there: %s coding-tools connect %s", titleOf(name), ProgramName(), name)
	}
	return err
}

// shownTool is one line of the list. The app gets it too.
type shownTool struct {
	CodexApproval bool           `json:"codexApproval,omitempty"`
	Tool          api.CodingTool `json:"tool"`
	Title         string         `json:"name"`
	State         api.ToolState  `json:"state"`
	Version       string         `json:"version"`
	Connected     bool           `json:"connected"`
	Problem       string         `json:"problem"` // why agents can't use it now, or empty
}

// CodingTools lists what agents could work with here, and what the owner has chosen.
func (r *Runner) CodingTools(ctx context.Context) error {
	now, err := r.connectedTools()
	if err != nil {
		return err
	}
	found := r.lookForTools(ctx)
	if ctx.Err() != nil {
		return ending{"stopped", "the check was stopped. Run the command again to finish the check"}
	}
	list := []shownTool{}
	for _, one := range found.Tools {
		if !slices.Contains(r.codingTools(), one.Tool) && !now.has(one.Tool) {
			continue // if it's there, it stands among the other programs
		}
		connected := now.has(one.Tool)
		list = append(list, shownTool{Tool: one.Tool, Title: titleOf(one.Tool), State: one.State, Version: one.Version, Connected: connected, Problem: r.toolProblem(ctx, one),
			CodexApproval: one.Tool == api.ToolCodex && connected && r.canApproveCodex()})
	}
	others := []otherProgram{} // never null
	for _, other := range r.otherPrograms(found) {
		if !slices.ContainsFunc(list, func(one shownTool) bool { return one.Title == other.Name }) {
			others = append(others, other)
		}
	}
	r.tell("codingTools", fields{"list": list, "others": others})
	for _, one := range list {
		words := "not connected"
		if one.Connected {
			words = "connected"
		}
		r.say("%-12s %s\n", one.Title, words)
		if one.Problem != "" {
			r.say("%-12s %s\n", "", one.Problem)
		}
	}
	for _, other := range others {
		r.say("%s\n", other.Text)
	}
	r.say("\nTo connect one, or all one after the other: %s coding-tools connect [name]\n", ProgramName())
	return nil
}

// toolProblem says why agents can't use a tool now, or nothing.
func (r *Runner) toolProblem(ctx context.Context, one api.ToolOnComputer) string {
	title := titleOf(one.Tool)
	if !slices.Contains(r.codingTools(), one.Tool) {
		return "This version can't use " + title + " yet. Choose another coding tool."
	}
	switch one.State {
	case api.ToolReady:
		if one.Key == api.KeyMissing {
			return "There is no API key for " + title + " yet, so agents can't start with it."
		}
		return ""
	case api.ToolMissing:
		return title + " wasn't found. Install it, then check again."
	case api.ToolTooOld:
		return title + " " + one.Version + " is too old. Update it."
	case api.ToolNeedsPackages:
		if one.Tool == api.ToolOpenCode || one.Tool == api.ToolKimi {
			return title + " needs Node and the program Sandbox Runtime, version " + srt.Version + ". On Linux, it also needs the system packages bubblewrap, socat and ripgrep. Install them, then check again."
		}
		return r.morePrograms()
	case api.ToolUnsupported:
		return "Agents can't work on this system yet, only on macOS and Linux."
	case api.ToolFound:
		if one.Tool == api.ToolOpenCode {
			return Sentence(r.openCodeMissing(ctx))
		}
		if one.Tool == api.ToolKimi {
			if r.app != nil {
				return "There is no API key for Kimi yet. Add one under \"Programs for agents\"."
			}
			return Sentence(noKimiKey())
		}
		return r.cantUse(one.Tool)
	}
	return title + " couldn't be checked, so we don't know whether it works. Start it once in a terminal and check again."
}

// openCodeMissing says why nobody answers OpenCode.
func (r *Runner) openCodeMissing(ctx context.Context) error {
	service, err := r.openCodeAI()
	if err != nil {
		return err
	}
	if service == (aiService{}) && r.app != nil {
		return errors.New("no AI service is chosen for OpenCode yet")
	}
	if service == (aiService{}) {
		return noAIService()
	}
	if !r.hasKeyFor(ctx, service) { // without reading it
		name, _, _ := apikey.NameOf(r.openCode(service).Company())
		return fmt.Errorf("there is no API key of %s for OpenCode yet", name)
	}
	return errors.New("OpenCode couldn't be checked, so we don't know whether it works")
}

const planRisk = "Codex uses your ChatGPT plan and may use credits. Dollar limits use estimated API prices. They cannot measure your remaining plan allowance."

func (r *Runner) canApproveCodex() bool {
	return r.real && r.codexOn && !r.besideOwn()
}

func (r *Runner) codexConsent() []string {
	if r.app == nil {
		return []string{
			"For just one ticket, sign in with ChatGPT using " + ProgramName() + " codex-sign-in APP-1. " + planRisk,
			"Or use " + ProgramName() + " codex-approve APP-1 to remember a sign-in for this connection. Approve each ticket in the terminal. Only one run at a time can use this sign-in. Use " + ProgramName() + " codex-forget to forget it.",
		}
	}
	steps := "Ticket approval is unavailable on this computer."
	if r.canApproveCodex() {
		steps = "When Codex is ready, open Coding tools, fill in Ticket number and choose Approve ticket. The first time, sign in with ChatGPT in your browser. Workngn remembers this separate sign-in for this connection. Choose Forget Codex sign-in to remove it."
	}
	return []string{
		"Connecting Codex doesn't approve any tickets. Approve each ticket separately. Only one run at a time can use the remembered sign-in.",
		steps,
		planRisk,
	}
}

// connectRisks say what a yes to one tool means: who reads, what it costs, and where it ends.
func (r *Runner) connectRisks(ctx context.Context, name api.CodingTool) ([]string, error) {
	limits, err := r.spending().limits()
	if err != nil {
		return nil, err
	}
	var risks []string
	if name == api.ToolOpenCode {
		service, err := r.openCodeAI()
		if err != nil {
			return nil, err
		}
		if service == (aiService{}) {
			return nil, noAIService()
		}
		if _, _, risks, err = r.checkOpenCodeAI(ctx, service); err != nil {
			return nil, err
		}
		risks = slices.Insert(risks, 0, fmt.Sprintf("It asks the model %s at %s.", service.Model, service.Address))
	} else {
		company, who := prices.Anthropic, "Anthropic"
		if name == api.ToolCodex {
			company, who = prices.OpenAI, "OpenAI"
		}
		if name == api.ToolKimi {
			company, who = prices.Moonshot, "Moonshot AI"
		}
		least, most := prices.Span(company, time.Now())
		const million = 1_000_000 // tokens
		risks = []string{
			fmt.Sprintf("Everything that an agent with %s reads goes to %s.", titleOf(name), who),
			fmt.Sprintf("Every run costs money on your own API key of %s. By our list, a million tokens cost US%s to US%s to read and US%s to US%s to write. It depends on the agent's model.",
				who, (least.Input * million).Down(), (most.Input * million).Down(), (least.Output * million).Down(), (most.Output * million).Down()),
		}
		if name == api.ToolCodex {
			if r.real {
				risks = append(risks[:1], r.codexConsent()...)
				risks = append(risks, "One response can exceed a limit before the runner sees its usage.")
			} else {
				risks = append(risks, codexCostRisk)
			}
		} else if name == api.ToolKimi {
			risks = append(slices.Insert(risks, 1, kimi.Training), openCodeCostRisk)
		} else {
			risks = append(risks, "What a run costs is an estimate. Your bill can differ.")
		}
	}
	risks = append(risks, "Your limits count for all coding tools together: "+limits.String()+".")
	if name != api.ToolClaude {
		risks = append(risks, "This opens no project. You allow "+titleOf(name)+" in the rules of each one.")
	}
	return risks, nil
}

// ConnectCodingTools asks one question for each tool, because each means another company, key and price. Without a word
// it goes through all that work here and aren't connected.
func (r *Runner) ConnectCodingTools(ctx context.Context, words ...string) error {
	now, err := r.connectedTools()
	if err != nil {
		return err
	}
	var only api.CodingTool
	if len(words) > 0 {
		if only, err = toolNamed(words[0]); err != nil {
			return err
		}
		if now.has(only) {
			return codingProblem(titleOf(only) + " is connected already")
		}
	}
	found := r.lookForTools(ctx)
	if ctx.Err() != nil {
		return ending{"stopped", "the check was stopped. Run the command again to finish the check"}
	}
	var ask []api.ToolOnComputer
	for _, one := range found.Tools {
		if only != "" && one.Tool != only || now.has(one.Tool) {
			continue
		}
		if one.State != api.ToolReady || !slices.Contains(r.codingTools(), one.Tool) {
			if only != "" {
				return errors.New(strings.TrimSuffix(r.toolProblem(ctx, one), "."))
			}
			continue
		}
		ask = append(ask, one)
	}
	if len(ask) == 0 {
		return codingProblem("there is no other coding tool here that agents could use")
	}
	return r.askCodingTools(ctx, ask)
}

// askCodingTools asks only about the programs that passed the check.
func (r *Runner) askCodingTools(ctx context.Context, ask []api.ToolOnComputer) error {
	var w *window
	if r.app == nil {
		w = openWindow(r.in, r.out)
	}
	connected := []string{}
	for _, one := range ask {
		title := titleOf(one.Tool)
		risks, err := r.connectRisks(ctx, one.Tool)
		if err != nil {
			return err
		}
		problem := r.toolProblem(ctx, one)
		yes := false
		if r.app != nil {
			yes = r.askApp(ctx, "codingToolQuestion", fields{"tool": one.Tool, "name": title, "version": one.Version, "risks": risks, "problem": problem})
		} else {
			r.say("%s %s\n\n- %s\n\n", title, one.Version, strings.Join(risks, "\n- "))
			if problem != "" {
				r.say("%s\n\n", problem)
			}
			yes = w.isYes(ctx, "May agents on this computer use "+title+"?")
			r.say("\n")
			if w.ended {
				if len(connected) > 0 {
					r.closing("Connected: " + strings.Join(connected, ", ") + ".")
				}
				return w.cancelled(errors.New("this tool wasn't connected"))
			}
		}
		if ctx.Err() != nil {
			break // what already got a yes stays
		}
		if !yes {
			continue
		}
		err = r.changeConnected(ctx, func(now *connectedTools) error {
			if !now.has(one.Tool) {
				now.Tools = append(now.Tools, one.Tool)
			}
			return nil
		})
		if err != nil {
			return err
		}
		connected = append(connected, title)
	}
	if len(connected) == 0 {
		return ending{"refused", "nothing was connected. Run " + ProgramName() + " coding-tools connect to try again"}
	}
	r.closing("Connected: " + strings.Join(connected, ", ") + ".")
	return nil
}

// DisconnectCodingTool needs no question, because nothing is lost. The app asks before.
func (r *Runner) DisconnectCodingTool(ctx context.Context, word string) error {
	name, err := toolNamed(word)
	if err != nil {
		return err
	}
	err = r.changeConnected(ctx, func(now *connectedTools) error {
		if !now.has(name) {
			return codingProblem(titleOf(name) + " isn't connected")
		}
		now.Tools = slices.DeleteFunc(now.Tools, func(one api.CodingTool) bool { return one == name })
		return nil
	})
	if err != nil {
		return err
	}
	if name == api.ToolCodex && r.real {
		if err = r.clearCodexLogins(true); err != nil {
			return err
		}
		r.closing("Codex is disconnected. Unused sign-ins and the remembered sign-in were removed. A run already in progress continues.")
		return nil
	}
	r.closing("Agents can't start with " + titleOf(name) + " on this computer any more. A run that already works goes on, and an API key stays saved.")
	return nil
}

// closing is the last sentence, in the terminal and in the app.
func (r *Runner) closing(text string) {
	r.say("%s\n", text)
	if r.app != nil {
		r.app.but = text
	}
}

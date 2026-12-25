package runner

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/mcp"
	"workbench/internal/runner/localtools"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
	"workbench/internal/visible"
)

// Programs on this computer during a run. This computer decides about every call by its own list, and makes it
// itself. The server checks the rights of the run first, and writes the call down for the page. So a call needs
// both.

const programRecord = "program-" // how the files with a program's processes begin, see cleanUp

// localPrograms are the ones that work for one start of an agent.
type localPrograms struct {
	runner *Runner
	run    api.RunForRunner
	from   server
	calls  requests
	place  func() localtools.Place // a new one each time
	tell   func(tool.Event)
	hide   *tool.Hider // for what a program says
	mu     sync.Mutex
	all    []*localProgram
}

type localProgram struct {
	id      string
	running *localtools.Running
	actions []mcp.Action
}

func (p *localPrograms) close() {
	p.mu.Lock()
	all := p.all
	p.all = nil
	p.mu.Unlock()
	for _, one := range all {
		one.running.Close()
	}
}

func (p *localPrograms) find(id string) *localProgram {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, one := range p.all {
		if one.id == id {
			return one
		}
	}
	return nil
}

func (l *localProgram) action(name string) (mcp.Action, bool) {
	at := slices.IndexFunc(l.actions, func(one mcp.Action) bool { return one.Name == name })
	if at < 0 {
		return mcp.Action{}, false
	}
	return l.actions[at], true
}

// open starts a program, if it's still what the person said yes to. If it isn't, or if it doesn't work, the agent
// works without it. The log on the page says so without a path, because more people read that.
func (p *localPrograms) open(ctx context.Context, wanted api.AgentTextTool, all *workspace.Connected) {
	without := func(why string) {
		p.tell(tool.Event{Kind: tool.Note, Text: quoted(wanted.Name) + " " + why + ", so the agent works without it."})
	}
	program, ok := p.runner.program(wanted.ToolId)
	if !ok {
		without("isn't on the list of this computer any more")
		return
	}
	running, err := localtools.Start(p.place(), program)
	var changed *localtools.ChangedError
	if errors.As(err, &changed) {
		p.runner.say("%s isn't what you said yes to, so agents work without it:\n    %s\nTo allow it again, add it once more with the same name.\n", quoted(program.Name), strings.Join(changed.Changes, "\n    "))
		without("has changed since the owner of this computer allowed it")
		return
	}
	if err != nil {
		without("didn't start")
		return
	}
	actions, _, err := running.Actions(ctx)
	if err != nil {
		running.Close()
		p.runner.say("%s doesn't work: %s.\n", quoted(program.Name), visible.Text(err.Error()))
		without("didn't answer properly")
		return
	}
	p.mu.Lock()
	p.all = append(p.all, &localProgram{program.ID, running, actions})
	p.mu.Unlock()
	for _, one := range actions {
		if program.Level(one) != mcp.Blocked {
			all.Add(workspace.Action{ToolID: program.ID, Tool: program.Name, Name: one.Name, About: p.hide.Clean(one.Description), Fields: one.Definition})
		}
	}
}

// level is what the list says right now about an action of a program that works.
func (p *localPrograms) level(program *localProgram, action mcp.Action) api.ProgramLevel {
	now, ok := p.runner.program(program.id)
	if !ok {
		return api.ProgramBlocked
	}
	switch level := now.Level(action); {
	case level == mcp.Allowed:
		return api.ProgramAllowed
	case level == mcp.Blocked:
		return api.ProgramBlocked
	case !p.runner.approves(p.run.ProjectId):
		return api.ProgramOff
	}
	return api.ProgramApproval
}

const notMade = "Our server couldn't be asked, so nothing was done. Go on without it."

// call makes one call for the agent, after the server has written it down. ask never makes it, so it can ask again.
func (p *localPrograms) call(ctx context.Context, program *localProgram, call api.NewToolCall, ask func(context.Context, api.NewToolCall) (api.ToolCallAnswer, int, error)) (api.ToolCallAnswer, error) {
	action, ok := program.action(call.Action)
	fields, good := mcp.CleanFields(call.Fields)
	if !ok || !good {
		return api.ToolCallAnswer{}, workspace.ErrWrong
	}
	level := p.level(program, action)
	call.Fields, call.Program = fields, &level
	answer, number, err := ask(ctx, call)
	if err != nil {
		if isLost(err) && !errors.Is(err, workspace.ErrWrong) {
			p.ended(ctx, api.EndedCall{Number: number, State: api.ToolCallFailed}) // perhaps it's written down there
			return api.ToolCallAnswer{State: api.ToolCallFailed, Text: notMade}, nil
		}
		return answer, err
	}
	switch {
	case answer.State == api.ToolCallAsked && level == api.ProgramApproval:
		// If this fails, a yes counts for nothing.
		if err := p.remember(askedCall{Number: number, Program: program.id, Action: action.Name, Fields: fields, Print: action.Print, At: time.Now()}); err != nil {
			p.runner.say("Couldn't write down what the agent asked: %s.\n", visible.Text(err.Error()))
		}
	case answer.State == api.ToolCallSending && level == api.ProgramAllowed && call.HeldKey == nil:
		return p.make(ctx, program, number, action.Name, fields), nil
	case answer.State == api.ToolCallSending: // the server can't allow what this computer doesn't
		return p.refuse(ctx, number, api.ToolCallBlocked), nil
	}
	return answer, nil
}

func (p *localPrograms) remember(call askedCall) error {
	now, err := p.calls.load(p.run.Id)
	if err != nil {
		return err
	}
	now.Call = &call
	return p.calls.save(p.run.Id, now)
}

func (p *localPrograms) make(ctx context.Context, program *localProgram, number int, action, fields string) api.ToolCallAnswer {
	state, text := program.running.Call(ctx, action, fields)
	p.ended(ctx, api.EndedCall{Number: number, State: state})
	return api.ToolCallAnswer{State: state, Text: p.hide.Clean(text)}
}

func (p *localPrograms) refuse(ctx context.Context, number int, reason api.ToolCallReason) api.ToolCallAnswer {
	p.ended(ctx, api.EndedCall{Number: number, State: api.ToolCallRefused, Reason: &reason})
	return api.ToolCallAnswer{State: api.ToolCallRefused, Reason: &reason}
}

// ended tells the server, also if the run is over by now. If it never hears it, the page says that nobody knows.
func (p *localPrograms) ended(ctx context.Context, end api.EndedCall) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	for try := 0; ; try++ {
		err := p.from.ask(ctx, "POST", "/api/v1/runner/runs/"+p.run.Id+"/ended-call", end, http.StatusNoContent, nil)
		if err == nil || !isLost(err) || try == len(lookUpPauses) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(lookUpPauses[try]):
		}
	}
}

// makeAllowed makes the call that a person allowed on the page. The page can only say yes or no: what is called is
// what this computer wrote down before anyone was asked. That it's used is written down first, so after a crash
// nobody makes it again.
func (p *localPrograms) makeAllowed(ctx context.Context, wanted *api.ProgramCall) api.ToolCallAnswer {
	if wanted == nil {
		return api.ToolCallAnswer{State: api.ToolCallUnknown}
	}
	now, err := p.calls.load(p.run.Id)
	stored := now.Call
	if err != nil || stored == nil || stored.Number != wanted.Number || stored.Program != wanted.ToolId || stored.Action != wanted.Action || stored.Fields != wanted.Fields {
		return p.refuse(ctx, wanted.Number, api.ToolCallChanged) // we never asked for this
	}
	if stored.Used {
		p.ended(ctx, api.EndedCall{Number: wanted.Number, State: api.ToolCallUnknown})
		return api.ToolCallAnswer{State: api.ToolCallUnknown}
	}
	if age := time.Since(stored.At); age < 0 || age > yesHolds {
		return p.refuse(ctx, wanted.Number, api.ToolCallLate)
	}
	program := p.find(stored.Program)
	if program == nil {
		return p.refuse(ctx, wanted.Number, api.ToolCallRemoved)
	}
	action, ok := program.action(stored.Action)
	if !ok || action.Print != stored.Print {
		return p.refuse(ctx, wanted.Number, api.ToolCallChanged)
	}
	switch p.level(program, action) {
	case api.ProgramBlocked:
		return p.refuse(ctx, wanted.Number, api.ToolCallBlocked)
	case api.ProgramOff:
		return p.refuse(ctx, wanted.Number, api.ToolCallOff)
	}
	stored.Used = true
	if err := p.calls.save(p.run.Id, now); err != nil {
		p.runner.say("Couldn't write down that a yes was used, so the call wasn't made: %s.\n", visible.Text(err.Error()))
		return p.refuse(ctx, wanted.Number, api.ToolCallChanged)
	}
	return p.make(ctx, program, stored.Number, stored.Action, stored.Fields)
}

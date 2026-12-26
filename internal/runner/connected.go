package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
)

const (
	toolLimit  = 90 * time.Second // the server waits for a tool itself, for about a minute
	toolAnswer = 16 << 20         // bytes, for everything that a tool can do
	mostTools  = 20               // in a workspace
)

// usesTools says if this start gets connected tools.
func usesTools(run api.RunForRunner, may ruling) bool {
	return run.Text.Tools != nil && len(*run.Text.Tools) > 0 && may.Once == ""
}

// patient is the same server, for requests during which it asks a tool.
func (s server) patient() server {
	client := *s.client
	client.Timeout = toolLimit
	s.client = &client
	return s
}

// openTools asks the server what the connected tools of a run can do now. A tool that doesn't work stops
// nothing: the agent works without it, and people see that in the log. No key ever comes here. It also starts the
// programs on this computer that the agent may use.
func openTools(ctx context.Context, from server, run api.RunForRunner, hide *tool.Hider, mine *localPrograms, tell func(tool.Event)) (*workspace.Connected, error) {
	from = from.patient()
	all := &workspace.Connected{Outgoing: hide.Outgoing}
	for i, one := range *run.Text.Tools {
		if i == mostTools {
			break
		}
		var got api.RunTool
		err := from.askUpTo(ctx, toolAnswer, "POST", "/api/v1/runner/runs/"+run.Id+"/tools/"+url.PathEscape(one.ToolId), nil, http.StatusOK, &got)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch {
		case err == nil && got.State == api.RunToolGone:
			tell(tool.Event{Kind: tool.Note, Text: fmt.Sprintf("The agent can't use %s any more, so it works without.", quoted(one.Name))})
			continue
		case err == nil && got.State == api.RunToolNeedsOwner:
			tell(tool.Event{Kind: tool.Note, Text: fmt.Sprintf("%s doesn't work until an owner of the workspace opens Connected tools and puts it right, so the agent works without it.", quoted(one.Name))})
			continue
		case err != nil || got.State != api.RunToolReady:
			tell(tool.Event{Kind: tool.Note, Text: fmt.Sprintf("%s didn't answer properly, so the agent works without it.", quoted(one.Name))})
			continue
		}
		if got.Program {
			mine.open(ctx, one, all)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		for _, action := range got.Actions {
			if !json.Valid([]byte(action.Fields)) {
				continue
			}
			all.Add(workspace.Action{ToolID: one.ToolId, Tool: one.Name, Name: action.Name, About: action.Description, Fields: json.RawMessage(action.Fields)})
		}
	}
	count := counted(run)
	ask := func(ctx context.Context, call api.NewToolCall) (answer api.ToolCallAnswer, number int, err error) {
		err = count(ctx, func(next int) (bool, error) {
			number = next
			call.Number, answer = number, api.ToolCallAnswer{}
			err := from.ask(ctx, "POST", "/api/v1/runner/runs/"+run.Id+"/calls", call, http.StatusOK, &answer)
			if answer.State == api.ToolCallAsked {
				all.Waits(number)
			}
			return answer.State != api.ToolCallLimit, err
		})
		return answer, number, err
	}
	all.Call = func(ctx context.Context, call api.NewToolCall) (api.ToolCallAnswer, error) {
		if program := mine.find(call.ToolId); program != nil {
			return mine.call(ctx, program, call, ask)
		}
		answer, _, err := ask(ctx, call)
		return answer, err
	}
	return all, nil
}

// waiting pauses the run for a call that a person has to allow, once the agent has ended by itself.
type waiting struct {
	agent
	others *workspace.Connected
}

func (w waiting) End() tool.End {
	end := w.agent.End()
	if number := w.others.Asked(); number > 0 && end.State == tool.Finished {
		end.Asked = &tool.Question{Text: end.Message, Call: number}
	}
	return end
}

// toolDecision is a call that a person was asked about, and what came of it.
type toolDecision struct {
	Tool   string `json:"tool"`
	Action string `json:"action"`
	Fields string `json:"fields"`
	Result string `json:"result"`
}

// hearsDecision says if this start is the one after the decision about a call.
func hearsDecision(run api.RunForRunner) bool {
	return run.Stretch != nil && run.Stretch.Number > 1 && run.Stretch.Question != nil &&
		run.Stretch.Question.Kind == api.RunQuestionKindAction && run.Stretch.Question.Call != nil
}

// makeAllowed lets the server make the call that a person was asked about, and returns what the agent hears.
// We don't say what the call is, and the server asks itself whether there is a yes. If its answer gets lost, we
// ask again, and it doesn't send the call a second time. If it's for a program on this computer, we make it here.
func makeAllowed(ctx context.Context, from server, run api.RunForRunner, hide *tool.Hider, mine *localPrograms) (all *toolDecision, err error) {
	from = from.patient()
	call := run.Stretch.Question.Call
	var answer api.ToolCallAnswer
	for try := 0; ; try++ {
		answer = api.ToolCallAnswer{State: api.ToolCallUnknown}
		err = from.ask(ctx, "POST", "/api/v1/runner/runs/"+run.Id+"/allowed-call", nil, http.StatusOK, &answer)
		if err == nil || !isLost(err) || try == len(lookUpPauses) {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(lookUpPauses[try]):
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil && !isLost(err) {
		return nil, err
	}
	if err != nil {
		answer = api.ToolCallAnswer{State: api.ToolCallUnknown}
	}
	if answer.State == api.ToolCallSending {
		answer = mine.makeAllowed(ctx, answer.Call)
	}
	text, _ := workspace.Say(call.Tool, answer)
	return &toolDecision{Tool: call.Tool, Action: call.Action, Fields: call.Fields, Result: hide.Clean(text)}, nil
}

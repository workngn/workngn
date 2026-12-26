package httpapi

import (
	"context"
	"errors"
	"net/http"

	"workbench/internal/api"
	"workbench/internal/connected"
	"workbench/internal/mcp"
	"workbench/internal/runs"
)

// The connected tools of one agent. Only its owner sends the first three.

func (s server) ListAgentTools(w http.ResponseWriter, r *http.Request, _, agentID string) {
	list, err := s.connected.ForAgent(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID)
	writeAgentTools(w, list, err)
}

func (s server) SetAgentTool(w http.ResponseWriter, r *http.Request, _, agentID, toolID string) {
	var body api.AgentToolSwitch
	if !readJSON(w, r, &body) {
		return
	}
	list, err := s.connected.SetTool(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, toolID, body.On)
	writeAgentTools(w, list, err)
}

func (s server) LimitAgentTool(w http.ResponseWriter, r *http.Request, _, agentID, toolID string) {
	var body api.NewAgentToolLimit
	if !readJSON(w, r, &body) {
		return
	}
	list, err := s.connected.LimitAction(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, toolID, body.Action, connected.Level(body.Level))
	writeAgentTools(w, list, err)
}

func writeAgentTools(w http.ResponseWriter, list []connected.ToolChoice, err error) {
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	reply := api.AgentToolList{Tools: []api.AgentTool{}} // an empty list, never null
	for _, one := range list {
		tool := api.AgentTool{Id: one.ID, Name: one.Name, Address: one.Address, On: one.On, Program: one.Program, NeedsOwner: one.Problem.NeedsOwner(), Actions: actionsToAPI(one.Actions)}
		for i := range tool.Actions {
			if level, limited := one.Limits[tool.Actions[i].Name]; limited {
				tool.Actions[i].Limit = new(api.ActionLevel(level))
			}
		}
		reply.Tools = append(reply.Tools, tool)
	}
	writeJSON(w, http.StatusOK, reply)
}

// OpenRunTool asks a tool what it can do. The runner sends this right before it starts the agent.
func (s server) OpenRunTool(w http.ResponseWriter, r *http.Request, runID, toolID string) {
	computer, ok := s.knownComputer(w, r)
	if !ok {
		return
	}
	reply := api.RunTool{State: api.RunToolGone, Actions: []api.RunToolAction{}}
	has, program, err := s.runs.OpenTool(r.Context(), computer, runID, toolID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	if !has {
		writeJSON(w, http.StatusOK, reply)
		return
	}
	if program {
		reply.State, reply.Program = api.RunToolReady, true
		writeJSON(w, http.StatusOK, reply)
		return
	}
	older, problem, err := s.connected.Refresh(r.Context(), computer.WorkspaceID, toolID)
	switch {
	case errors.Is(err, connected.ErrNotFound): // removed right now, with its key
		writeJSON(w, http.StatusOK, reply)
		return
	case err != nil:
		writeToolProblem(w, err)
		return
	case problem.NeedsOwner():
		reply.State = api.RunToolNeedsOwner
		writeJSON(w, http.StatusOK, reply)
		return
	case problem != connected.Works:
		reply.State = api.RunToolProblem
		writeJSON(w, http.StatusOK, reply)
		return
	}
	list, err := s.runs.KeepActions(r.Context(), computer, runID, toolID, older)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply.State = api.RunToolReady
	for _, one := range list {
		reply.Actions = append(reply.Actions, api.RunToolAction{Name: one.Name, Description: one.Description, Fields: string(one.Fields)})
	}
	writeJSON(w, http.StatusOK, reply)
}

// callBody is how much a computer can send for one call. The fields are packed twice.
const callBody = 256 << 10

// CallTool makes one call for an agent. The order matters: first it's decided and written down, and only then
// sent. So after a crash, nobody sends it again.
func (s server) CallTool(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.NewToolCall
	if !ok || !readJSONUpTo(w, r, callBody, &body) {
		return
	}
	fields, ok := mcp.CleanFields(body.Fields)
	if !ok {
		writeRunProblem(w, runs.ErrInvalidCall)
		return
	}
	call := runs.Call{Number: body.Number, ToolID: body.ToolId, Action: body.Action, Fields: fields, HeldKey: body.HeldKey != nil && *body.HeldKey}
	if body.Program != nil {
		call.Program = runs.ProgramLevel(*body.Program)
	}
	noted, err := s.runs.NoteCall(r.Context(), computer, runID, call)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.ToolCallAnswer{State: api.ToolCallState(noted.State)}
	switch {
	case noted.Reason != "":
		reply.Reason = new(api.ToolCallReason(noted.Reason))
	case noted.State == runs.CallSending && noted.Program: // the computer makes it, and knows itself if it did so already
	case noted.State == runs.CallSending && noted.Again:
		reply.State = api.ToolCallUnknown
	case noted.State == runs.CallSending:
		reply, err = s.sendCall(r.Context(), runID, body.Number, noted, connected.Call{ToolID: body.ToolId, Action: body.Action, Fields: fields})
		if err != nil {
			writeRunProblem(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

// sendCall sends a call that is written down, and saves how it ended.
func (s server) sendCall(ctx context.Context, runID string, number int, noted runs.Noted, call connected.Call) (api.ToolCallAnswer, error) {
	call.Schema, call.Older = noted.Schema, noted.Older
	end, text := s.connected.Call(ctx, noted.WorkspaceID, call)
	state, reason := runs.CallState(end), runs.Refusal("")
	if end == connected.NeedsOwner { // people see it as refused, and the agent goes on like after any other failure
		state, reason, end = runs.CallRefused, runs.RefusedOwner, connected.Failed
	}
	err := s.runs.EndCall(context.WithoutCancel(ctx), runID, number, state, reason)
	return api.ToolCallAnswer{State: api.ToolCallState(end), Text: text}, err
}

// EndProgramCall is for a call that the computer made itself.
func (s server) EndProgramCall(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.EndedCall
	if !ok || !readJSON(w, r, &body) {
		return
	}
	var reason runs.Refusal
	if body.Reason != nil {
		reason = runs.Refusal(*body.Reason)
	}
	if err := s.runs.EndProgramCall(r.Context(), computer, runID, body.Number, runs.CallState(body.State), reason); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MakeAllowedCall makes the call that the owner of the computer was asked about. The computer only says for
// which run. Everything else is what we stored before anyone was asked.
func (s server) MakeAllowedCall(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	if !ok {
		return
	}
	call, err := s.runs.TakeAllowed(r.Context(), computer, runID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.ToolCallAnswer{State: api.ToolCallState(call.State)}
	switch {
	case call.Reason != "":
		reply.Reason = new(api.ToolCallReason(call.Reason))
	case call.State == runs.CallSending && call.Program:
		reply.Call = &api.ProgramCall{Number: call.Number, ToolId: call.ToolID, Action: call.Action, Fields: call.Fields}
	case call.State == runs.CallSending && call.Again:
		reply.State = api.ToolCallUnknown
	case call.State == runs.CallSending:
		reply, err = s.sendCall(r.Context(), runID, call.Number, call.Noted, connected.Call{ToolID: call.ToolID, Action: call.Action, Fields: call.Fields})
		if err != nil {
			writeRunProblem(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

// ListToolCalls shows people what an agent wanted from tools. It runs after the access check.
func (s server) ListToolCalls(w http.ResponseWriter, r *http.Request, _, runID string) {
	list, err := s.runs.Calls(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.ToolCallList{Calls: []api.ToolCall{}} // an empty list, never null
	for _, one := range list {
		shown := api.ToolCall{Number: one.Number, Tool: one.Tool, Action: one.Action, Fields: one.Fields, AskedAt: one.AskedAt, State: api.ToolCallState(one.State)}
		if one.Reason != "" {
			shown.Reason = new(api.ToolCallReason(one.Reason))
		}
		if one.DecidedBy != "" {
			shown.DecidedBy = &one.DecidedBy
		}
		reply.Calls = append(reply.Calls, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

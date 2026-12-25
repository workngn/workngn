package httpapi

import (
	"errors"
	"net/http"

	"workbench/internal/addresses"
	"workbench/internal/api"
	"workbench/internal/connected"
	"workbench/internal/secrets"
)

// The tools that owners connect for the whole workspace. Everything here runs after the access check, and
// only owners get further than that. No answer holds a key, and none is ever logged.

func (s server) ListConnectedTools(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.connected.List(r.Context(), workspaceOf(r))
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	reply := api.ConnectedToolList{SecretsKey: api.Usable, Tools: []api.ConnectedTool{}} // an empty list, never null
	switch problem := s.connected.SecretsProblem(); {
	case errors.Is(problem, secrets.ErrNoKey):
		reply.SecretsKey = api.Missing
	case problem != nil:
		reply.SecretsKey = api.Broken
	}
	for _, tool := range list {
		reply.Tools = append(reply.Tools, toolToAPI(tool))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) AddConnectedTool(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewConnectedTool
	if !readJSON(w, r, &body) {
		return
	}
	tool, err := s.connected.Add(r.Context(), workspaceOf(r), accountOf(r).ID, connected.NewTool{Name: body.Name, Address: body.Address, Key: toolKey(body.Header, body.Key)})
	writeTool(w, http.StatusCreated, tool, err)
}

func (s server) ReplaceConnectedToolKey(w http.ResponseWriter, r *http.Request, _, toolID string) {
	var body api.ConnectedToolKey
	if !readJSON(w, r, &body) {
		return
	}
	tool, err := s.connected.ReplaceKey(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, toolKey(body.Header, body.Key))
	writeTool(w, http.StatusOK, tool, err)
}

func (s server) RemoveConnectedTool(w http.ResponseWriter, r *http.Request, _, toolID string, params api.RemoveConnectedToolParams) {
	if err := s.connected.Remove(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, params.Now != nil && *params.Now == "true"); err != nil {
		writeToolProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CheckConnectedTool asks the tool. If it refuses, the reply is still good: it says what went wrong.
func (s server) CheckConnectedTool(w http.ResponseWriter, r *http.Request, _, toolID string) {
	tool, err := s.connected.Check(r.Context(), workspaceOf(r), accountOf(r).ID, toolID)
	writeTool(w, http.StatusOK, tool, err)
}

func (s server) SetConnectedToolLevel(w http.ResponseWriter, r *http.Request, _, toolID string) {
	var body api.NewActionLevel
	if !readJSON(w, r, &body) {
		return
	}
	tool, err := s.connected.SetLevel(r.Context(), workspaceOf(r), accountOf(r).ID, toolID, body.Action, body.Print, connected.Level(body.Level))
	writeTool(w, http.StatusOK, tool, err)
}

// toolKey hides the key at once, before anything can log it.
func toolKey(header, key *string) (entered connected.Key) {
	if header != nil {
		entered.Header = *header
	}
	if key != nil {
		entered.Text = secrets.NewText(*key)
	}
	return entered
}

func writeTool(w http.ResponseWriter, status int, tool connected.Tool, err error) {
	if err != nil {
		writeToolProblem(w, err)
		return
	}
	writeJSON(w, status, toolToAPI(tool))
}

func toolToAPI(tool connected.Tool) api.ConnectedTool {
	reply := api.ConnectedTool{
		Id: tool.ID, Name: tool.Name, Address: tool.Address, HasKey: tool.HasKey, KeyReadable: tool.Readable,
		KeyAddedBy: tool.AddedBy, KeyAddedAt: tool.AddedAt, CheckedAt: tool.CheckedAt, LeftOut: tool.LeftOut,
	}
	if tool.Header != "" {
		reply.Header = &tool.Header
	}
	if words := tool.Problem.Words(tool.Name); words != "" {
		reply.Problem = &words
	}
	if len(tool.UsedBy) > 0 {
		list := []api.ToolUse{}
		for _, one := range tool.UsedBy {
			use := api.ToolUse{AgentName: one.Agent}
			if one.Ticket != "" {
				use.Ticket = &one.Ticket
			}
			list = append(list, use)
		}
		reply.UsedBy = &list
	}
	reply.Actions = actionsToAPI(tool.Actions)
	return reply
}

func actionsToAPI(actions []connected.Action) []api.ToolAction {
	reply := []api.ToolAction{} // an empty list, never null
	for _, one := range actions {
		action := api.ToolAction{
			Name: one.Name, Description: one.Description, Print: one.Print, Level: api.ActionLevel(one.Level), Changed: onlyTrue(one.Changed),
			Fields: []api.ToolActionField{},
		}
		if more := one.More(); more != "" {
			action.Definition = &more
		}
		for _, field := range one.Fields {
			shown := api.ToolActionField{Name: field.Name, Required: field.Required}
			if field.Kind != "" {
				shown.Kind = &field.Kind
			}
			if field.Description != "" {
				shown.Description = &field.Description
			}
			action.Fields = append(action.Fields, shown)
		}
		reply = append(reply, action)
	}
	return reply
}

// writeToolProblem turns the errors of this part into replies, and leaves the others to writeProblem.
func writeToolProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	switch {
	case errors.Is(err, connected.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "Give the tool a name with up to 40 characters.")
	case errors.Is(err, connected.ErrInvalidKey):
		reply(http.StatusBadRequest, api.InvalidRequest, "That can't be the key of a tool. It has 8 to 4,000 characters, without spaces or line breaks.")
	case errors.Is(err, connected.ErrInvalidHeader):
		reply(http.StatusBadRequest, api.InvalidRequest, "The key can't go into this header. The tool's own instructions name the right one, such as X-Api-Key.")
	case errors.Is(err, connected.ErrInvalidLevel):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose allowed, needs approval or blocked.")
	case errors.Is(err, connected.ErrKeyShown):
		reply(http.StatusBadRequest, api.InvalidRequest, "The key is also in the name, the address or the header, where people would see it. Enter it only as the key.")
	case errors.Is(err, addresses.ErrInvalid):
		reply(http.StatusBadRequest, api.InvalidRequest, "The address must look like https://tool.example.com/mcp, without a password or a question mark in it.")
	case errors.Is(err, addresses.ErrUnsafe):
		reply(http.StatusBadRequest, api.InvalidRequest, "The server may not connect to this address. Use a public address that starts with https://, or ask the server's administrator to allow it with TOOLS_LOCAL_ADDRESSES.")
	case errors.Is(err, connected.ErrNameTaken):
		reply(http.StatusConflict, api.ToolNameTaken, "This workspace already has a tool with that name. Choose another one.")
	case errors.Is(err, connected.ErrTooMany):
		reply(http.StatusConflict, api.TooManyTools, "This workspace has 20 tools, and more aren't possible. Remove one first.")
	case errors.Is(err, connected.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This tool isn't connected any more.")
	case errors.Is(err, connected.ErrNoAction):
		reply(http.StatusConflict, api.ToolChanged, "The tool doesn't have this action any more. Nothing was saved.")
	case errors.Is(err, connected.ErrActionChanged):
		reply(http.StatusConflict, api.ToolChanged, "The tool changed this action in the meantime, so nothing was saved. Look at it again, then choose.")
	case errors.Is(err, connected.ErrKeyChanged):
		reply(http.StatusConflict, api.ToolChanged, "Someone replaced the key during the check. Check the tool again.")
	case errors.Is(err, connected.ErrOneAtATime):
		reply(http.StatusTooManyRequests, api.ToolCheckBusy, "You already check a tool. Wait until that ends, then try again.")
	case errors.Is(err, connected.ErrChecksHere), errors.Is(err, connected.ErrTooManyChecks):
		reply(http.StatusTooManyRequests, api.ToolCheckBusy, "Others are checking tools right now. Try again in a minute.")
	case errors.Is(err, connected.ErrStopping):
		reply(http.StatusServiceUnavailable, api.ServerStopping, "The server is restarting. Try again in a moment.")
	default:
		writeProblem(w, err)
	}
}

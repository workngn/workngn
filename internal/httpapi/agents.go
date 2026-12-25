package httpapi

import (
	"net/http"

	"workbench/internal/agents"
	"workbench/internal/api"
)

// Every request here runs after the access check. An agent itself never sends one.

func (s server) ListAgents(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.agents.List(r.Context(), workspaceOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.AgentList{Agents: []api.Agent{}} // an empty list, never null
	for _, agent := range list {
		reply.Agents = append(reply.Agents, agentReply(agent))
	}
	writeJSON(w, http.StatusOK, reply)
}

// CreateAgent prepares an agent on one of the person's own computers. Nothing starts it yet.
func (s server) CreateAgent(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewAgent
	if !readJSON(w, r, &body) {
		return
	}
	created, err := s.agents.Create(r.Context(), workspaceOf(r).ID, accountOf(r).ID,
		agents.Details{ID: body.Id, Name: body.Name, Instructions: body.Instructions, ComputerID: body.ComputerId, Tool: string(body.Tool), Model: body.Model, Level: string(body.Level)})
	writeAgent(w, http.StatusCreated, created, err)
}

func (s server) ChangeAgent(w http.ResponseWriter, r *http.Request, _, agentID string) {
	var body api.AgentChange
	if !readJSONUpTo(w, r, 2*bodyLimit, &body) { // it holds the instructions twice
		return
	}
	changed, err := s.agents.Change(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID,
		agents.Change{Name: edit(body.Name), Instructions: edit(body.Instructions), ComputerID: edit(body.ComputerId), Tool: edit(body.Tool), Model: edit(body.Model), Level: edit(body.Level), WorkspaceTools: body.WorkspaceTools})
	writeAgent(w, http.StatusOK, changed, err)
}

func edit(change *api.TextChange) *agents.Edit {
	if change == nil {
		return nil
	}
	return &agents.Edit{From: change.From, To: change.To}
}

func (s server) ArchiveAgent(w http.ResponseWriter, r *http.Request, _, agentID string) {
	archived, err := s.agents.Archive(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID)
	writeAgent(w, http.StatusOK, archived, err)
}

func (s server) RestoreAgent(w http.ResponseWriter, r *http.Request, _, agentID string) {
	restored, err := s.agents.Restore(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID)
	writeAgent(w, http.StatusOK, restored, err)
}

// ShareAgent lets another member use the person's agent.
func (s server) ShareAgent(w http.ResponseWriter, r *http.Request, _, agentID, personID string) {
	shared, err := s.agents.Share(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, personID)
	writeAgent(w, http.StatusOK, shared, err)
}

func (s server) UnshareAgent(w http.ResponseWriter, r *http.Request, _, agentID, personID string) {
	taken, err := s.agents.Unshare(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, personID)
	writeAgent(w, http.StatusOK, taken, err)
}

func writeAgent(w http.ResponseWriter, status int, agent agents.Agent, err error) {
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, status, agentReply(agent))
}

func agentReply(agent agents.Agent) api.Agent {
	users := []api.AgentUser{} // an empty list, never null
	for _, person := range agent.Users {
		users = append(users, api.AgentUser{Id: person.ID, Name: person.Name})
	}
	return api.Agent{
		Id: agent.ID, Name: agent.Name, Instructions: agent.Instructions, Tool: api.CodingTool(agent.Tool), Model: agent.Model, Level: api.ThinkingLevel(agent.Level), OwnerId: agent.OwnerID, OwnerName: agent.OwnerName,
		ComputerId: agent.ComputerID, ComputerName: agent.ComputerName, Status: api.AgentStatus(agent.State),
		LastSeenAt: agent.LastSeenAt, Archived: agent.Archived, Users: users, WorkspaceTools: onlyTrue(agent.WorkspaceTools),
	}
}

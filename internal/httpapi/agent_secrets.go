package httpapi

import (
	"net/http"

	"workbench/internal/agents"
	"workbench/internal/api"
	"workbench/internal/secrets"
)

// Only an agent's owner sends these. No answer holds a value, and none is ever logged.

func (s server) ListAgentSecrets(w http.ResponseWriter, r *http.Request, _, agentID string) {
	list, err := s.agents.Secrets(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID)
	writeSecrets(w, list, err)
}

func (s server) AddAgentSecret(w http.ResponseWriter, r *http.Request, _, agentID string) {
	var body api.NewAgentSecret
	if !readJSON(w, r, &body) {
		return
	}
	list, err := s.agents.AddSecret(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID,
		agents.NewSecret{Name: body.Name, Website: body.Website, Value: secrets.NewText(body.Value)})
	writeSecrets(w, list, err)
}

func (s server) ReplaceAgentSecret(w http.ResponseWriter, r *http.Request, _, agentID, name string) {
	var body api.AgentSecretValue
	if !readJSON(w, r, &body) {
		return
	}
	list, err := s.agents.ReplaceSecret(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, name, secrets.NewText(body.Value))
	writeSecrets(w, list, err)
}

func (s server) DeleteAgentSecret(w http.ResponseWriter, r *http.Request, _, agentID, name string) {
	list, err := s.agents.DeleteSecret(r.Context(), workspaceOf(r).ID, accountOf(r).ID, agentID, name)
	writeSecrets(w, list, err)
}

func writeSecrets(w http.ResponseWriter, list []agents.Secret, err error) {
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.AgentSecretList{Secrets: []api.AgentSecret{}} // an empty list, never null
	for _, one := range list {
		reply.Secrets = append(reply.Secrets, api.AgentSecret{Name: one.Name, Website: one.Website, ChangedAt: one.ChangedAt, Unreadable: onlyTrue(!one.Readable)})
	}
	writeJSON(w, http.StatusOK, reply)
}

package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/workspaces"
)

// ListWorkspaces returns the workspaces of the person who is signed in.
func (s server) ListWorkspaces(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	list, err := s.workspaces.List(r.Context(), account.ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.WorkspaceList{Workspaces: []api.Workspace{}} // an empty list, never null
	for _, workspace := range list {
		reply.Workspaces = append(reply.Workspaces, s.toAPI(workspace))
	}
	writeJSON(w, http.StatusOK, reply)
}

// CreateWorkspace makes a workspace owned by the person who is signed in.
func (s server) CreateWorkspace(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	var body api.WorkspaceDetails
	if !readJSON(w, r, &body) {
		return
	}
	created, err := s.workspaces.Create(r.Context(), account.ID, body.Name)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.toAPI(created))
}

// RenameWorkspace runs after the access check, which found the workspace and the person's role.
func (s server) RenameWorkspace(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.WorkspaceRename
	if !readJSON(w, r, &body) {
		return
	}
	renamed, err := s.workspaces.RenameFrom(r.Context(), workspaceOf(r), accountOf(r).ID, body.Name, body.NameFrom)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toAPI(renamed))
}

func (s server) toAPI(workspace workspaces.Workspace) api.Workspace {
	return api.Workspace{Id: workspace.ID, Name: workspace.Name, Role: api.Role(workspace.Role), Files: s.files.Ready(), AgentSecrets: onlyTrue(s.agents.KeepsSecrets())}
}

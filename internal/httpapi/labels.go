package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/projects"
)

// Everything here runs after the access check, so the person belongs to the workspace.

func (s server) ListLabels(w http.ResponseWriter, r *http.Request, _, projectID string) {
	list, err := s.projects.Labels(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID)
	if err != nil {
		writeProjectProblem(w, err)
		return
	}
	reply := api.LabelList{Labels: []api.Label{}}
	for _, label := range list {
		reply.Labels = append(reply.Labels, labelToAPI(label))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) CreateLabel(w http.ResponseWriter, r *http.Request, _, projectID string) {
	var body api.NewLabel
	if !readJSON(w, r, &body) {
		return
	}
	created, err := s.projects.CreateLabel(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID, body.Id, body.Name, string(body.Color))
	writeLabel(w, http.StatusCreated, created, err)
}

func (s server) ChangeLabel(w http.ResponseWriter, r *http.Request, _, projectID, labelID string) {
	var body api.LabelChanges
	if !readJSON(w, r, &body) {
		return
	}
	changed, err := s.projects.ChangeLabel(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID, labelID,
		projects.LabelChanges{Name: body.Name, Color: (*string)(body.Color)})
	writeLabel(w, http.StatusOK, changed, err)
}

func (s server) DeleteLabel(w http.ResponseWriter, r *http.Request, _, projectID, labelID string) {
	if err := s.projects.DeleteLabel(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID, labelID); err != nil {
		writeProjectProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeLabel(w http.ResponseWriter, status int, label projects.Label, err error) {
	if err != nil {
		writeProjectProblem(w, err)
		return
	}
	writeJSON(w, status, labelToAPI(label))
}

func labelToAPI(label projects.Label) api.Label {
	return api.Label{Id: label.ID, Name: label.Name, Color: api.LabelColor(label.Color)}
}

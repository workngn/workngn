package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/computers"
)

// ListFolders and RemoveFolder are for the page. The other two are for the computer, with its key.

func (s server) ListFolders(w http.ResponseWriter, r *http.Request, _, computerID string) {
	list, err := s.computers.Folders(r.Context(), workspaceOf(r).ID, accountOf(r).ID, computerID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.FolderList{Folders: []api.ApprovedFolder{}} // an empty list, never null
	for _, folder := range list {
		reply.Folders = append(reply.Folders, api.ApprovedFolder{
			ProjectId: folder.ProjectID, Prefix: folder.Prefix, ProjectName: folder.Project, Name: folder.Name, Removed: folder.Removed, Answers: folder.Answers,
		})
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) RemoveFolder(w http.ResponseWriter, r *http.Request, _, computerID, projectID string) {
	if err := s.computers.RemoveFolder(r.Context(), workspaceOf(r).ID, accountOf(r).ID, computerID, projectID); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fromComputer finds the connected computer that sends a request, or answers the request itself.
func (s server) fromComputer(w http.ResponseWriter, r *http.Request) (computers.Known, bool) {
	key, ok := runnerKey(w, r)
	if !ok {
		return computers.Known{}, false
	}
	computer, err := s.computers.Find(r.Context(), key)
	if err != nil {
		writeProblem(w, err)
		return computers.Known{}, false
	}
	return computer, true
}

func (s server) ListRunnerProjects(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.fromComputer(w, r)
	if !ok {
		return
	}
	list, err := s.computers.Choices(r.Context(), computer)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.RunnerChoices{Projects: []api.RunnerChoice{}} // an empty list, never null
	for _, one := range list {
		reply.Projects = append(reply.Projects, api.RunnerChoice{Id: one.ID, Name: one.Name, Prefix: one.Prefix})
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) FindRunnerProject(w http.ResponseWriter, r *http.Request, prefix string) {
	computer, ok := s.fromComputer(w, r)
	if !ok {
		return
	}
	project, err := s.computers.FindProject(r.Context(), computer, prefix)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.RunnerProject{
		Id: project.ID, Name: project.Name, Prefix: project.Prefix, WorkspaceName: project.Workspace, People: append([]string{}, project.People...),
	})
}

func (s server) SaveRunnerFolders(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.fromComputer(w, r)
	if !ok {
		return
	}
	var body api.RunnerFolderList
	if !readJSON(w, r, &body) {
		return
	}
	var list []computers.Folder
	for _, folder := range body.Folders {
		list = append(list, computers.Folder{ApprovalID: folder.ApprovalId, ProjectID: folder.ProjectId, Name: folder.Name, Answers: folder.Answers})
	}
	removed, err := s.computers.SaveFolders(r.Context(), computer, list)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.RemovedFolders{Removed: append([]string{}, removed...)})
}

func (s server) SaveRunnerPrograms(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.fromComputer(w, r)
	if !ok {
		return
	}
	var body api.RunnerProgramList
	if !readJSON(w, r, &body) {
		return
	}
	var list []computers.Program
	for _, one := range body.Programs {
		list = append(list, computers.Program{ID: one.Id, Name: one.Name})
	}
	if err := s.computers.SavePrograms(r.Context(), computer, list); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

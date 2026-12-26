package httpapi

import (
	"errors"
	"net/http"

	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/projects"
)

// Everything here runs after the access check, so the person belongs to the workspace.

func (s server) ListProjects(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.projects.List(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeProjectProblem(w, err)
		return
	}
	reply := api.ProjectList{Projects: []api.Project{}}
	for _, project := range list {
		reply.Projects = append(reply.Projects, projectToAPI(project))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) CreateProject(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewProject
	if !readJSON(w, r, &body) {
		return
	}
	created, err := s.projects.Create(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.Id, body.Name, body.Prefix, body.HomeChannelId)
	writeProject(w, http.StatusCreated, created, err)
}

func (s server) ChangeProject(w http.ResponseWriter, r *http.Request, _, projectID string) {
	var body api.ProjectChanges
	if !readJSON(w, r, &body) {
		return
	}
	changed, err := s.projects.Change(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID, projects.Changes{
		Name: body.Name, Prefix: body.Prefix, NameFrom: body.NameFrom, PrefixFrom: body.PrefixFrom,
	})
	writeProject(w, http.StatusOK, changed, err)
}

func writeProject(w http.ResponseWriter, status int, project projects.Project, err error) {
	if err != nil {
		writeProjectProblem(w, err)
		return
	}
	writeJSON(w, status, projectToAPI(project))
}

// writeProjectProblem knows the problems of projects, and leaves all others to writeProblem.
func writeProjectProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	switch {
	case errors.Is(err, projects.ErrInvalidName):
		reply(http.StatusBadRequest, api.InvalidRequest, "The name must have 1 to 80 characters, and at least one that can be seen.")
	case errors.Is(err, projects.ErrInvalidPrefix):
		reply(http.StatusBadRequest, api.InvalidRequest, "Use 2 to 6 letters from A to Z for the prefix.")
	case errors.Is(err, projects.ErrInvalidID):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, projects.ErrIDTaken):
		reply(http.StatusConflict, api.IdTaken, "This project can't be created. Reload the page, then try again.")
	case errors.Is(err, projects.ErrPrefixTaken):
		// It doesn't say who has the prefix, because this person may not be able to see that project.
		reply(http.StatusConflict, api.PrefixTaken, "This prefix can't be used. Choose another one.")
	case errors.Is(err, projects.ErrPrefixFixed):
		reply(http.StatusConflict, api.PrefixFixed, "The prefix can't change any more, because the project has tickets.")
	case errors.Is(err, projects.ErrInvalidLabelName):
		reply(http.StatusBadRequest, api.InvalidRequest, "The name must have 1 to 30 characters, and at least one that can be seen.")
	case errors.Is(err, projects.ErrInvalidColor):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, projects.ErrLabelTaken):
		reply(http.StatusConflict, api.LabelTaken, "The project already has a label with this name.")
	case errors.Is(err, projects.ErrNoLabel):
		reply(http.StatusNotFound, api.NotFound, "This label doesn't exist any more.")
	case errors.Is(err, projects.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone else changed the project in the meantime.")
	case errors.Is(err, projects.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This project doesn't exist.")
	case errors.Is(err, channels.ErrArchived):
		reply(http.StatusConflict, api.ChannelArchived, "The project's home channel is archived. Anyone who can see it can restore it.")
	default:
		writeProblem(w, err)
	}
}

func projectToAPI(project projects.Project) api.Project {
	return api.Project{Id: project.ID, Name: project.Name, Prefix: project.Prefix, HomeChannelId: project.HomeChannelID}
}

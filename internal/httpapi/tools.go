package httpapi

import (
	"cmp"
	"net/http"

	"workbench/internal/api"
	"workbench/internal/computers"
)

// CheckComputer is for the page, and SaveRunnerTools is for the computer, with its key.

func (s server) CheckComputer(w http.ResponseWriter, r *http.Request, _, computerID string) {
	if err := s.computers.AskToCheck(r.Context(), workspaceOf(r).ID, accountOf(r).ID, computerID); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) SaveRunnerTools(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.fromComputer(w, r)
	if !ok {
		return
	}
	var body api.RunnerTools
	if !readJSON(w, r, &body) {
		return
	}
	found := computers.Tools{Git: string(body.Git), GitVersion: body.GitVersion}
	if body.Tools == nil { // an older runner only knows Claude Code
		body.Tools = []api.ToolOnComputer{{Tool: api.ToolClaude, State: body.Claude, Version: body.ClaudeVersion, Key: cmp.Or(body.Key, api.KeyUnsupported)}}
	}
	for _, one := range body.Tools {
		found.Coding = append(found.Coding, computers.Tool{Tool: string(one.Tool), State: string(one.State), Version: one.Version, Key: string(one.Key), Connected: one.Connected})
	}
	if err := s.computers.SaveTools(r.Context(), computer, found); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

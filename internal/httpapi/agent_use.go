package httpapi

import (
	"net/http"
	"time"

	"workbench/internal/api"
	"workbench/internal/runs"
)

const monthFormat = "2006-01"

// monthFrom reads a month such as 2026-12. Without one, it's empty. If it can't be read, the reply is already sent.
func monthFrom(w http.ResponseWriter, text *string) (month time.Time, ok bool) {
	if text == nil {
		return month, true
	}
	month, err := time.Parse(monthFormat, *text)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, api.Problem{Code: api.InvalidRequest, Message: "The month must look like 2026-12."})
	}
	return month, err == nil
}

// GetAgentUse shows an owner everyone's runs added up, and a member only their own.
func (s server) GetAgentUse(w http.ResponseWriter, r *http.Request, _ string, params api.GetAgentUseParams) {
	month, ok := monthFrom(w, params.Month)
	if !ok {
		return
	}
	use, err := s.runs.Use(r.Context(), workspaceOf(r), accountOf(r).ID, month)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.AgentUse{
		Month: use.Month.Format(monthFormat), Total: useLineToAPI(use.Total),
		Agents: useLinesToAPI(use.Agents), Tools: useLinesToAPI(use.Tools), Models: useLinesToAPI(use.Models),
	}
	for _, month := range use.Months {
		reply.Months = append(reply.Months, month.Format(monthFormat))
	}
	if use.People != nil { // only for owners
		people := useLinesToAPI(use.People)
		reply.People = &people
	}
	writeJSON(w, http.StatusOK, reply)
}

func useLinesToAPI(lines []runs.UseLine) []api.AgentUseLine {
	list := make([]api.AgentUseLine, len(lines)) // an empty list, never null
	for i, line := range lines {
		list[i] = useLineToAPI(line)
	}
	return list
}

func useLineToAPI(line runs.UseLine) api.AgentUseLine {
	reply := api.AgentUseLine{
		Name: line.Name, Runs: line.Runs, UnknownCost: line.Unknown, Seconds: int64(line.Worked.Seconds()), Cost: line.Billions,
		UnknownTokens: line.UnknownTokens, Input: line.Tokens.Input, Cached: line.Tokens.Cached, Output: line.Tokens.Output,
	}
	if line.Owner != "" {
		reply.Owner = &line.Owner
	}
	if line.Gone {
		reply.Gone = &line.Gone
	}
	return reply
}

package httpapi

import (
	"errors"
	"net/http"

	"workbench/internal/api"
	"workbench/internal/runs"
	"workbench/internal/tickets"
)

// Both run after the access check, so the person belongs to the workspace.

func (s server) ListTicketSuggestions(w http.ResponseWriter, r *http.Request, _, ticketID string) {
	list, err := s.tickets.Suggestions(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.TicketSuggestions{Suggestions: []api.TicketSuggestion{}} // an empty list, never null
	for _, one := range list {
		shown := api.TicketSuggestion{
			Id: one.ID, Agent: api.Author{Id: one.AgentID, Name: one.AgentName}, Starter: api.Author{Id: one.StarterID, Name: one.StarterName},
			Run: one.Run, Ticket: api.RequestedTicket{Id: one.RunTicketID, ProjectId: one.RunProjectID, Name: one.RunTicket}, MadeAt: one.MadeAt,
			Changes: []api.SuggestedChange{},
		}
		for _, change := range one.Changes {
			shown.Changes = append(shown.Changes, api.SuggestedChange{Field: api.SuggestedChangeField(change.Field), From: change.From, To: change.To, Outdated: change.Outdated})
		}
		reply.Suggestions = append(reply.Suggestions, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) DecideTicketSuggestion(w http.ResponseWriter, r *http.Request, _, ticketID, suggestionID string) {
	var body api.NewSuggestionDecision
	if !readJSON(w, r, &body) {
		return
	}
	if !body.Decision.Valid() {
		writeJSON(w, http.StatusBadRequest, api.Problem{Code: api.InvalidRequest, Message: "The request can't be read."})
		return
	}
	stop := ""
	if body.Stop != nil {
		stop = *body.Stop
	}
	ticket, err := s.tickets.Decide(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID, suggestionID, body.Decision == api.Accept, stop)
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	switch {
	case errors.Is(err, tickets.ErrNoSuggestion):
		reply(http.StatusNotFound, api.NotFound, "This suggestion doesn't exist any more.")
	case errors.Is(err, tickets.ErrDecided):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone has already decided about this suggestion.")
	case errors.Is(err, tickets.ErrOutdated):
		reply(http.StatusConflict, api.ChangedMeanwhile, "The ticket has changed since the agent suggested this, so nothing was changed.")
	case errors.Is(err, runs.ErrNeedsYes):
		reply(http.StatusConflict, api.StartNeedsYes, "This would start the ticket's agent, and a suggestion can't do that. You can change the status yourself and decline the suggestion.")
	default:
		writeTicket(w, http.StatusOK, ticket, err)
	}
}

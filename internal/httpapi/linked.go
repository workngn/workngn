package httpapi

import (
	"net/http"

	"workbench/internal/accounts"
	"workbench/internal/api"
)

const linkedLimit = 100 // messages and tickets together

// ListLinked changes nothing. The IDs come in the body, because the servers in front of this one often write
// every address into a log.
func (s server) ListLinked(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.LinkedIds
	if !readJSON(w, r, &body) {
		return
	}
	if len(body.Messages)+len(body.Tickets) > linkedLimit {
		writeProblem(w, accounts.InvalidError{Message: "The request can't be read."})
		return
	}
	workspaceID, userID := workspaceOf(r).ID, accountOf(r).ID
	found, err := s.messages.Linked(r.Context(), workspaceID, userID, body.Messages)
	if err != nil {
		writeProblem(w, err)
		return
	}
	tickets, err := s.tickets.WithIDs(r.Context(), workspaceID, userID, body.Tickets)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.Linked{Messages: []api.LinkedMessage{}, Tickets: ticketsToAPI(tickets).Tickets}
	for _, one := range found {
		message := api.LinkedMessage{Id: one.ID, ChannelId: one.ChannelID}
		if one.ThreadID != "" {
			message.ThreadId = &one.ThreadID
		}
		if one.Deleted {
			message.Deleted = &one.Deleted
		}
		reply.Messages = append(reply.Messages, message)
	}
	writeJSON(w, http.StatusOK, reply)
}

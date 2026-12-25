package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/messages"
)

// SearchMessages changes nothing. What people look for comes in the body, because the servers in
// front of this one often write every address into a log.
func (s server) SearchMessages(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.MessageSearch
	if !readJSON(w, r, &body) {
		return
	}
	page, err := s.messages.Search(r.Context(), workspaceOf(r).ID, accountOf(r).ID, messages.Search{
		Words: orZero(body.Words), PersonID: orZero(body.Person), ChannelID: orZero(body.Channel),
		From: orZero(body.From), Until: orZero(body.Until), Before: orZero(body.Before),
	})
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.MessageSearchPage{Results: []api.FoundMessage{}, Earlier: page.Earlier} // the list is never null in the answer
	for _, one := range page.Results {
		reply.Results = append(reply.Results, api.FoundMessage{ChannelId: one.ChannelID, Message: messageToAPI(one.Message)})
	}
	writeJSON(w, http.StatusOK, reply)
}

// SearchTickets is the same for tickets.
func (s server) SearchTickets(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.TicketSearch
	if !readJSON(w, r, &body) {
		return
	}
	page, err := s.tickets.Search(r.Context(), workspaceOf(r).ID, accountOf(r).ID, messages.Search{
		Words: orZero(body.Words), PersonID: orZero(body.Person), ChannelID: orZero(body.Channel),
		From: orZero(body.From), Until: orZero(body.Until),
	}, orZero(body.Before))
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.TicketSearchPage{Tickets: []api.Ticket{}, Earlier: page.Earlier}
	for _, ticket := range page.Tickets {
		reply.Tickets = append(reply.Tickets, ticketToAPI(ticket))
	}
	writeJSON(w, http.StatusOK, reply)
}

// orZero gives the empty value for something that was left out.
func orZero[T any](value *T) (result T) {
	if value != nil {
		result = *value
	}
	return result
}

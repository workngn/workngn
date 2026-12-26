package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"workbench/internal/agents"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/messages"
	"workbench/internal/runs"
	"workbench/internal/tickets"
)

// Everything here runs after the access check, so the person belongs to the workspace.

func (s server) ListTickets(w http.ResponseWriter, r *http.Request, _, projectID string, params api.ListTicketsParams) {
	if params.Older != nil && *params.Older == "true" {
		list, err := s.tickets.List(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID)
		if err != nil {
			writeTicketProblem(w, err)
			return
		}
		writeTickets(w, list)
		return
	}
	list, older, err := s.tickets.Recent(r.Context(), workspaceOf(r).ID, projectID, accountOf(r).ID)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := ticketsToAPI(list)
	if len(older) > 0 {
		reply.Older = &api.OlderTickets{Done: older[tickets.Done], Cancelled: older[tickets.Cancelled]}
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) ListMyTickets(w http.ResponseWriter, r *http.Request, _ string, params api.ListMyTicketsParams) {
	if params.Left != nil {
		list, err := s.tickets.LeftOpen(r.Context(), workspaceOf(r).ID, accountOf(r).ID, *params.Left)
		if err != nil {
			writeTicketProblem(w, err)
			return
		}
		writeTickets(w, list)
		return
	}
	list, err := s.tickets.Mine(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	writeTickets(w, list)
}

func (s server) ListMyRuns(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.tickets.Awaiting(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.MyRunList{Runs: []api.MyRun{}}
	for _, one := range list {
		run := api.MyRun{Ticket: ticketToAPI(one.Ticket), Number: one.Run, Since: one.Since, WorkedSeconds: one.Worked}
		if one.Waiting != "" {
			if one.Waiting == "turn" && !s.computers.IsOpen(one.ComputerID) {
				one.Waiting = "offline"
			}
			run.Waiting = &one.Waiting
		}
		if one.Question != "" {
			run.Question = &one.Question
			run.Command = &one.Command
		}
		if one.Ended != "" {
			ended := api.MyRunEnded(one.Ended)
			run.Ended = &ended
			run.Reason, run.Detail = unlessEmpty(one.Reason), unlessEmpty(one.Detail)
		}
		reply.Runs = append(reply.Runs, run)
	}
	writeJSON(w, http.StatusOK, reply)
}

// ListNamedTickets changes nothing. The names come in the body, because the servers in front of this
// one often write every address into a log.
func (s server) ListNamedTickets(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.TicketNames
	if !readJSON(w, r, &body) {
		return
	}
	list, err := s.tickets.Named(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.Names)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	writeTickets(w, list)
}

func writeTickets(w http.ResponseWriter, list []tickets.Ticket) {
	writeJSON(w, http.StatusOK, ticketsToAPI(list))
}

func ticketsToAPI(list []tickets.Ticket) api.TicketList {
	reply := api.TicketList{Tickets: []api.Ticket{}}
	for _, ticket := range list {
		reply.Tickets = append(reply.Tickets, ticketToAPI(ticket))
	}
	return reply
}

func (s server) CreateTicket(w http.ResponseWriter, r *http.Request, _, projectID string) {
	var body api.NewTicket
	if !readJSON(w, r, &body) {
		return
	}
	wanted := tickets.NewTicket{ID: body.Id, Title: body.Title}
	if body.Description != nil {
		wanted.Description = *body.Description
	}
	if body.Status != nil {
		wanted.Status = tickets.Status(*body.Status)
	}
	if body.Priority != nil {
		wanted.Priority = tickets.Priority(*body.Priority)
	}
	if body.AssigneeId != nil {
		wanted.AssigneeID = *body.AssigneeId
	}
	if body.LabelIds != nil {
		wanted.Labels = *body.LabelIds
	}
	if body.Thread != nil {
		wanted.Thread = &tickets.Thread{ChannelID: body.Thread.ChannelId, MessageID: body.Thread.MessageId}
	}
	created, err := s.tickets.CreateNew(r.Context(), workspaceOf(r).ID, accountOf(r).ID, projectID, wanted)
	if wanted.Thread != nil && errors.Is(err, channels.ErrArchived) {
		writeProblem(w, err) // it can also be the thread's channel
		return
	}
	writeTicket(w, http.StatusCreated, created, err)
}

func (s server) GetThreadTicket(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	taken, ticket, err := s.tickets.OfThread(r.Context(), workspaceOf(r).ID, accountOf(r).ID, tickets.Thread{ChannelID: channelID, MessageID: messageID})
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.ThreadTicket{Taken: taken}
	if ticket != nil {
		shown := ticketToAPI(*ticket)
		reply.Ticket = &shown
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) GetTicket(w http.ResponseWriter, r *http.Request, _, ticketID string) {
	ticket, err := s.tickets.Get(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID)
	writeTicket(w, http.StatusOK, ticket, err)
}

func (s server) ChangeTicket(w http.ResponseWriter, r *http.Request, _, ticketID string) {
	var body api.TicketChanges
	if !readJSON(w, r, &body) {
		return
	}
	changes := tickets.Changes{
		Title: body.Title, TitleFrom: body.TitleFrom, Description: body.Description,
		Status: (*tickets.Status)(body.Status), Priority: (*tickets.Priority)(body.Priority), AssigneeID: body.AssigneeId, AgentID: body.AgentId,
	}
	if body.AddLabelIds != nil {
		changes.AddLabels = *body.AddLabelIds
	}
	if body.RemoveLabelIds != nil {
		changes.RemoveLabels = *body.RemoveLabelIds
	}
	if body.DescriptionVersion != nil {
		changes.DescriptionVersion = *body.DescriptionVersion
	}
	if place := body.Place; place != nil {
		changes.Place = &tickets.Place{}
		if place.Below != nil {
			changes.Place.Below = *place.Below
		}
		if place.Above != nil {
			changes.Place.Above = *place.Above
		}
	}
	if body.Stop != nil {
		changes.Stop = *body.Stop
	}
	if yes := body.Start; yes != nil {
		changes.Yes = &tickets.Yes{AgentID: yes.AgentId, ComputerID: yes.ComputerId, Text: yes.Text, Minutes: yes.Minutes, Cost: yes.Cost, Tool: toolFrom(yes.Tool), Model: yes.Model, Level: string(yes.Level)}
		if yes.Continues != nil {
			changes.Yes.Continues = *yes.Continues
		}
		if yes.Comments != nil {
			changes.Yes.Comments = strings.Join(*yes.Comments, ",")
		}
		changes.Seen = tickets.Seen{Status: tickets.Status(yes.TicketStatus), AgentID: yes.TicketAgentId, Run: yes.TicketRun}
		changes.Yes.Workspace = yes.Workspace != nil && *yes.Workspace
	}
	changed, err := s.tickets.Change(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID, changes)
	writeTicket(w, http.StatusOK, changed, err)
}

func (s server) ListTicketChanges(w http.ResponseWriter, r *http.Request, _, ticketID string, params api.ListTicketChangesParams) {
	before, ok := readBefore(w, params.Before)
	if !ok {
		return
	}
	lines, earlier, err := s.tickets.History(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID, before)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.TicketHistory{Changes: []api.TicketChange{}, Earlier: earlier}
	for _, line := range lines {
		change := api.TicketChange{
			Number: line.Number, Field: api.TicketChangeField(line.Field),
			ChangedAt: line.ChangedAt,
		}
		if line.AgentID != "" {
			change.Agent = &api.Author{Id: line.AgentID, Name: line.AgentName}
		} else {
			change.Person = &api.Author{Id: line.PersonID, Name: line.PersonName}
		}
		if line.SuggesterID != "" {
			change.SuggestedBy = &api.Author{Id: line.SuggesterID, Name: line.SuggesterName}
		}
		if line.From != "" {
			change.From = &line.From
		}
		if line.To != "" {
			change.To = &line.To
		}
		reply.Changes = append(reply.Changes, change)
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) ListTicketLinks(w http.ResponseWriter, r *http.Request, _, ticketID string) {
	links, err := s.tickets.Links(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID)
	writeLinks(w, links, err)
}

func (s server) AddTicketLink(w http.ResponseWriter, r *http.Request, _, ticketID string) {
	var body api.NewTicketLink
	if !readJSON(w, r, &body) {
		return
	}
	links, err := s.tickets.AddLink(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID, tickets.LinkKind(body.Kind), body.TicketId)
	writeLinks(w, links, err)
}

func (s server) RemoveTicketLink(w http.ResponseWriter, r *http.Request, _, ticketID, kind, otherID string) {
	links, err := s.tickets.RemoveLink(r.Context(), workspaceOf(r).ID, ticketID, accountOf(r).ID, tickets.LinkKind(kind), otherID)
	writeLinks(w, links, err)
}

func writeLinks(w http.ResponseWriter, links tickets.Links, err error) {
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.TicketLinks{Links: []api.TicketLink{}, UnseenBlocks: links.UnseenBlocks}
	for _, link := range links.List {
		reply.Links = append(reply.Links, api.TicketLink{Kind: api.TicketLinkKind(link.Kind), Ticket: ticketToAPI(link.Ticket)})
	}
	writeJSON(w, http.StatusOK, reply)
}

func writeTicket(w http.ResponseWriter, status int, ticket tickets.Ticket, err error) {
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	writeJSON(w, status, ticketToAPI(ticket))
}

// writeTicketProblem knows the problems of tickets, and leaves all others to writeProjectProblem.
func writeTicketProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	var cant tickets.CantContinue
	switch {
	case errors.As(err, &cant):
		reply(http.StatusConflict, api.CannotContinue, string(cant))
	case errors.Is(err, tickets.ErrInvalidTitle):
		reply(http.StatusBadRequest, api.InvalidRequest, "The title must have 1 to 200 characters, and at least one that can be seen.")
	case errors.Is(err, tickets.ErrInvalidDescription):
		reply(http.StatusBadRequest, api.InvalidRequest, "The description can have up to 10,000 characters.")
	case errors.Is(err, tickets.ErrInvalidAssignee):
		reply(http.StatusBadRequest, api.InvalidRequest, "This person can't see the ticket, so it can't be assigned to them.")
	case errors.Is(err, tickets.ErrInvalidLabel):
		reply(http.StatusBadRequest, api.InvalidRequest, "This label doesn't exist any more.")
	case errors.Is(err, tickets.ErrInvalidStatus), errors.Is(err, tickets.ErrInvalidPriority):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, tickets.ErrChangedMeanwhile):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone else changed the title in the meantime.")
	case errors.Is(err, tickets.ErrNoStart):
		reply(http.StatusConflict, api.ChangedMeanwhile, "Someone else has just moved this ticket or started an agent on it, so nothing was changed. Look at it, then decide again.")
	case errors.Is(err, tickets.ErrDescriptionChanged):
		reply(http.StatusConflict, api.DescriptionChanged, "Someone else changed the description in the meantime.")
	case errors.Is(err, tickets.ErrInvalidLink):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, tickets.ErrSameTicket):
		reply(http.StatusConflict, api.LinkNotAllowed, "A ticket can't be linked to itself.")
	case errors.Is(err, tickets.ErrLoop):
		// This and the next one don't say which ticket is in the way, because this person may not be able to see it.
		reply(http.StatusConflict, api.LinkNotAllowed, "These tickets would wait for each other, directly or through others.")
	case errors.Is(err, tickets.ErrOneLevel):
		reply(http.StatusConflict, api.LinkNotAllowed, "A ticket can have one parent, and a sub-ticket can't have sub-tickets of its own. One of these two already has a parent or sub-tickets.")
	case errors.Is(err, tickets.ErrOtherProject):
		reply(http.StatusConflict, api.LinkNotAllowed, "A sub-ticket must be in the same project as its parent.")
	case errors.Is(err, tickets.ErrOtherReaders):
		reply(http.StatusConflict, api.LinkNotAllowed, "These two can't be linked, because one is in a private channel and not everyone who sees the other can see it.")
	case errors.Is(err, tickets.ErrInvalidID), errors.Is(err, tickets.ErrTooManyNames):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	case errors.Is(err, tickets.ErrIDTaken):
		reply(http.StatusConflict, api.IdTaken, "This ticket can't be created. Reload the page, then try again.")
	case errors.Is(err, runs.ErrNotAllowed):
		reply(http.StatusForbidden, api.AgentNotAllowed, "You can't start this agent here. It takes someone who may use it, and its owner must see the ticket too.")
	case errors.Is(err, runs.ErrNeedsYes):
		reply(http.StatusConflict, api.StartNeedsYes, "This change would start an agent. Open the ticket to confirm it.")
	case errors.Is(err, runs.ErrStopNeedsYes):
		reply(http.StatusConflict, api.StopNeedsYes, "An agent works on this ticket, and this change would stop it, so nothing was changed. Try again to decide.")
	case errors.Is(err, runs.ErrAgentArchived):
		writeProblem(w, agents.ErrArchived)
	case errors.Is(err, runs.ErrOpen):
		reply(http.StatusConflict, api.AgentBusy, "The agent already works on this ticket.")
	case errors.Is(err, runs.ErrStillStopping):
		reply(http.StatusConflict, api.AgentBusy, "The agent is still stopping. Try again in a moment.")
	case errors.Is(err, tickets.ErrHasTicket):
		// It doesn't say which one, because this person may not be able to see it.
		reply(http.StatusConflict, api.ThreadHasTicket, "This thread already has a ticket.")
	case errors.Is(err, tickets.ErrOtherPeople):
		reply(http.StatusConflict, api.ThreadNotAllowed, "You can't link this thread to that project. For a public channel, choose a public project. For a private channel, choose a project that uses this channel as its home.")
	case errors.Is(err, messages.ErrIsReply):
		reply(http.StatusBadRequest, api.InvalidRequest, "Only the first message of a thread can become a ticket.")
	case errors.Is(err, tickets.ErrNotFound), errors.Is(err, runs.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This ticket doesn't exist.")
	default:
		writeProjectProblem(w, err)
	}
}

func ticketToAPI(ticket tickets.Ticket) api.Ticket {
	reply := api.Ticket{
		Id: ticket.ID, ProjectId: ticket.ProjectID, Number: ticket.Number, Title: ticket.Title, Status: api.TicketStatus(ticket.Status),
		Creator: api.Author{Id: ticket.CreatorID, Name: ticket.CreatorName}, CreatedAt: ticket.CreatedAt,
		ChannelId: ticket.ChannelID, ThreadId: ticket.ThreadID,
		Priority: api.TicketPriority(ticket.Priority), Version: ticket.Version, DescriptionVersion: ticket.DescriptionVersion, Place: ticket.Place,
	}
	if ticket.MakerID != "" {
		reply.MadeBy = &api.TicketMaker{Agent: api.Author{Id: ticket.MakerID, Name: ticket.MakerName}}
		if ticket.MadeInID != "" {
			reply.MadeBy.Run = &api.TicketMakerRun{Number: ticket.MadeInNumber, TicketId: ticket.MadeInID, TicketName: ticket.MadeIn}
		}
	}
	if ticket.AwaitingDecision {
		reply.AwaitingDecision = &ticket.AwaitingDecision
	}
	if ticket.NeedsAttention {
		reply.NeedsAttention = &ticket.NeedsAttention
	}
	if ticket.AssigneeID != "" {
		reply.Assignee = &api.Assignee{Kind: api.AssigneeKind("person"), Id: ticket.AssigneeID, Name: ticket.AssigneeName}
		if ticket.AssigneeLeft {
			reply.Assignee.Left = &ticket.AssigneeLeft
		}
	}
	if ticket.AgentID != "" {
		reply.Assignee = &api.Assignee{Kind: api.AssigneeKindAgent, Id: ticket.AgentID, Name: ticket.AgentName}
		if ticket.AssigneeLeft {
			reply.Assignee.Left = &ticket.AssigneeLeft
		}
	}
	if ticket.Blocked {
		reply.Blocked = &ticket.Blocked
	}
	if ticket.LabelIDs != "" {
		ids := strings.Split(ticket.LabelIDs, ",")
		reply.LabelIds = &ids
	}
	if ticket.Description != "" {
		reply.Description = &ticket.Description
	}
	return reply
}

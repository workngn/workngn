package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/runs"
	"workbench/internal/tickets"
)

// AskWorkspace looks something up for an agent, or writes for it. The runner asks with its computer's key, never the agent.
func (s server) AskWorkspace(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.NewWorkspaceRequest
	if !ok || !readJSON(w, r, &body) {
		return
	}
	lookup := runs.Lookup{Number: body.Number, Kind: string(body.Kind), About: body.About}
	if body.Text != nil {
		lookup.Text = *body.Text
	}
	if change := body.Change; change != nil {
		lookup.Change = tickets.Suggested{
			Title: textOf(change.Title), Description: textOf(change.Description), Status: tickets.Status(textOf(change.Status)),
			Priority: tickets.Priority(textOf(change.Priority)), AddLabel: textOf(change.AddLabel), RemoveLabel: textOf(change.RemoveLabel),
		}
	}
	answer, err := s.runs.LookUp(r.Context(), computer, runID, lookup)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.WorkspaceAnswer{State: api.WorkspaceAnswerState(answer.State), Messages: []api.MessageForAgent{}, Tickets: []api.TicketForAgent{}, More: answer.More}
	for _, one := range answer.Messages {
		reply.Messages = append(reply.Messages, api.MessageForAgent{Id: one.ID, Channel: one.Channel, Author: one.Author, SentAt: one.SentAt, Text: one.Text, Cut: one.Cut})
	}
	for _, one := range answer.Tickets {
		shown := api.TicketForAgent{
			Name: one.Name, Title: one.Title, Description: one.Description, Status: one.Status, Priority: one.Priority, Assignee: one.Assignee, ThreadId: one.ThreadID,
		}
		if len(one.Labels) > 0 {
			shown.Labels = &one.Labels
		}
		if len(one.ProjectLabels) > 0 {
			shown.ProjectLabels = &one.ProjectLabels
		}
		reply.Tickets = append(reply.Tickets, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

// ListWorkspaceRequests shows people what an agent looked up. It runs after the access check.
func (s server) ListWorkspaceRequests(w http.ResponseWriter, r *http.Request, _, runID string) {
	list, err := s.runs.WorkspaceUse(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.WorkspaceRequestList{Requests: []api.WorkspaceRequest{}} // an empty list, never null
	for _, one := range list {
		shown := api.WorkspaceRequest{Number: one.Number, Kind: api.WorkspaceRequestKind(one.Kind), About: one.About, AskedAt: one.AskedAt, Done: one.Done, Found: one.Found}
		shown.Failed = onlyTrue(one.Failed)
		shown.LimitReached = onlyTrue(one.LimitReached)
		if one.ThreadID != "" {
			shown.Thread = &api.RequestedThread{ChannelId: one.ChannelID, ChannelName: one.ChannelName, MessageId: one.ThreadID}
		}
		if one.TicketName != "" {
			shown.Ticket = &api.RequestedTicket{Id: one.TicketID, ProjectId: one.ProjectID, Name: one.TicketName}
		}
		reply.Requests = append(reply.Requests, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

// onlyTrue leaves out a no, for fields that are missing then.
func onlyTrue(yes bool) *bool {
	if !yes {
		return nil
	}
	return &yes
}

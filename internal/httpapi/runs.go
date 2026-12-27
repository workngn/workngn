package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"workbench/internal/api"
	"workbench/internal/computers"
	"workbench/internal/runs"
	"workbench/internal/tickets"
)

// ListTicketRuns runs after the access check.
func (s server) ListTicketRuns(w http.ResponseWriter, r *http.Request, _, ticketID string) {
	list, err := s.runs.OfTicket(r.Context(), workspaceOf(r).ID, accountOf(r).ID, ticketID)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	reply := api.AgentRunList{Runs: []api.AgentRun{}} // an empty list, never null
	for _, run := range list {
		shown := api.AgentRun{
			Id: run.ID, Number: run.Number, State: api.AgentRunState(run.State), Stopping: run.Stopping, NeedsFolder: run.NeedsFolder, TextChanged: run.TextChanged, ComputerChanged: run.ComputerChanged, PausedUntil: run.PausedUntil, BlockedBy: blockersToAPI(run.Blocked), Reason: run.Reason, Detail: run.Detail,
			Agent: api.Author{Id: run.AgentID, Name: run.AgentName}, Starter: api.Author{Id: run.StarterID, Name: run.StarterName},
			CreatedAt: run.CreatedAt, TakenAt: run.TakenAt, EndedAt: run.EndedAt,
			Tool: codingToAPI(run.Tool), Model: run.AskedModel, Level: api.ThinkingLevel(run.AskedLevel),
		}
		if run.Model != "" {
			shown.UsedModel = &run.Model
		}
		shown.Question = questionToAPI(run.Asked)
		shown.Workspace = onlyTrue(run.WorkspaceTools)
		if shown.Question != nil && run.Work != nil && run.Asked.Kind == runs.KindCommand {
			shown.Question.FilesChanged = &run.Work.Files
		}
		if run.StoppedBy != "" {
			shown.StoppedBy = &run.StoppedBy
		}
		if run.HoldReason != "" {
			shown.HoldReason = &run.HoldReason
		}
		if run.ComputerName != "" {
			shown.ComputerName = &run.ComputerName
		}
		if (run.EndedAt != nil || run.State == runs.Paused) && run.CostKnown {
			shown.Cost = &run.Cost
		}
		if len(run.Sent) > 0 {
			sent := []api.RunMessage{}
			for _, one := range run.Sent {
				shown := api.RunMessage{Number: one.Number, MessageId: one.MessageID, Author: one.Author, SentAt: *one.SentAt, Text: one.Text, State: api.RunMessageState(one.State)}
				if one.ChosenBy != "" {
					shown.ChosenBy = &one.ChosenBy
				}
				if one.Gone != "" {
					gone := api.RunMessageGone(one.Gone)
					shown.Gone = &gone
				}
				sent = append(sent, shown)
			}
			shown.Messages = &sent
		}
		if run.TakenAt != nil {
			shown.WorkedSeconds, shown.WorkingSince = &run.Worked, run.WorkingSince
		}
		if work := run.Work; work != nil {
			names := func(list []string) []string { return append([]string{}, list...) } // never null
			shown.Work = &api.RunWork{
				Folder: work.Folder, Branch: run.Branch, Commit: run.Commit, Saved: work.Saved, Files: work.Files, Hidden: work.Hidden,
				LeftOut: names(work.LeftOut), Hooks: names(work.Hooks), Unclear: names(work.Unclear),
			}
			if len(work.Secret) > 0 {
				shown.Work.Secret = &work.Secret
			}
			if work.SecretsLost && !work.Saved {
				shown.Work.OnlyInFolder = new(api.SecretsLost)
			}
		}
		if sum := run.Summary; sum != nil {
			shown.Summary = &api.RunSummary{Said: sum.Said, Cut: sum.Cut, Ran: sum.Ran, ChangedAfter: sum.ChangedAfter, Commands: []api.RunCommand{}}
			for _, one := range sum.Commands {
				shown.Summary.Commands = append(shown.Summary.Commands, api.RunCommand{Text: one.Text, Failed: one.Failed})
			}
		}
		if run.OwnerID != "" {
			shown.ComputerOwner = &api.Author{Id: run.OwnerID, Name: run.OwnerName}
		}
		if yes := run.Accepted; yes != nil {
			shown.Accepted = &api.RunAcceptance{Person: api.Author{Id: yes.PersonID, Name: yes.PersonName}, Commit: yes.Commit, AcceptedAt: yes.At}
		}
		if run.Continues > 0 {
			shown.Continues = &run.Continues
		}
		shown.ConnectedTools = onlyTrue(run.Tools)
		if run.CommentsGone {
			shown.CommentsGone = &run.CommentsGone
		}
		reply.Runs = append(reply.Runs, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

// PreviewTicketRun runs after the access check.
func (s server) PreviewTicketRun(w http.ResponseWriter, r *http.Request, _, ticketID string, params api.PreviewTicketRunParams) {
	var agentID string // empty for the one that the ticket has
	if params.AgentId != nil {
		agentID = *params.AgentId
	}
	var continues string
	var leaveOut []string
	if params.Continues != nil {
		continues = *params.Continues
	}
	if params.LeaveOut != nil {
		leaveOut = strings.Split(*params.LeaveOut, ",")
	}
	offer, err := s.runs.Preview(r.Context(), workspaceOf(r).ID, accountOf(r).ID, ticketID, agentID, continues, leaveOut)
	if err != nil {
		writeTicketProblem(w, err)
		return
	}
	start := api.RunStart{AgentId: offer.AgentID, ComputerId: offer.ComputerID, Text: offer.Text, Minutes: offer.Minutes, Cost: offer.Cost, Tool: codingToAPI(offer.Tool), Model: offer.Model, Level: api.ThinkingLevel(offer.Level),
		TicketStatus: api.TicketStatus(offer.Seen.Status), TicketAgentId: offer.Seen.AgentID, TicketRun: offer.Seen.Run}
	if offer.Continues != "" {
		ids := strings.FieldsFunc(offer.Comments, func(r rune) bool { return r == ',' })
		start.Continues, start.Comments = &offer.Continues, &ids
	}
	start.Workspace = onlyTrue(offer.Workspace)
	var private *string
	if offer.PrivateChannel != "" {
		private = &offer.PrivateChannel
	}
	var leaves *api.RunLeft
	if left := offer.Leaves; left != nil {
		leaves = &api.RunLeft{AgentName: left.AgentName, Branch: left.Branch, Run: left.Number}
	}
	writeJSON(w, http.StatusOK, api.RunPreview{
		WorkspaceChannel: private, Leaves: leaves,
		AgentName: offer.AgentName, OwnerName: offer.OwnerName, ComputerName: offer.ComputerName, Channel: channelOf(offer.RunnerVersion), NeedsFolder: offer.NeedsFolder, BlockedBy: blockersToAPI(offer.Blocked), Text: agentText(offer.Gets),
		Start: start,
	})
}

func blockersToAPI(by *runs.Blocked) *api.RunBlockers {
	if by == nil {
		return nil
	}
	return &api.RunBlockers{Tickets: append([]string{}, by.By...), Unseen: by.Unseen} // never null
}

func agentText(text runs.Text) api.AgentText {
	shown := api.AgentText{Parts: []api.AgentTextPart{}, LeftOut: text.LeftOut}
	for _, part := range text.Parts {
		one := api.AgentTextPart{Kind: api.AgentTextPartKind(part.Kind), Text: part.Text, SentAt: part.SentAt}
		if part.Gone != "" {
			gone := api.AgentTextPartGone(part.Gone)
			one.Gone = &gone
			if part.GoneAt != nil {
				one.GoneBy, one.GoneAt = &part.GoneBy, part.GoneAt
			}
		}
		if part.Author != "" {
			one.Author = &part.Author
		}
		if part.ChosenBy != "" {
			one.ChosenBy = &part.ChosenBy
		}
		if at := part.Place; at != nil {
			side := api.AgentTextPartSide(at.Side)
			one.File, one.Side, one.Line, one.Quote = &at.File, &side, &at.Line, &at.Quote
		}
		switch {
		case part.Kind == "project":
			one.File = &part.About
		case part.Ticket != "":
			link := api.AgentTextPartLink(part.About)
			one.Ticket, one.Link = &part.Ticket, &link
		}
		shown.Parts = append(shown.Parts, one)
	}
	if len(text.Skills) > 0 {
		list := []api.AgentTextSkill{}
		for _, one := range text.Skills {
			list = append(list, api.AgentTextSkill{SkillId: one.ID, Name: one.Name, Description: one.Description, Version: one.Number, TakenAway: one.TakenAway})
		}
		shown.Skills = &list
	}
	if len(text.Secrets) > 0 {
		list := []api.AgentTextSecret{}
		for _, one := range text.Secrets {
			list = append(list, api.AgentTextSecret{Name: one.Name, Website: one.Website, TakenAway: one.TakenAway})
		}
		shown.Secrets = &list
	}
	if len(text.Tools) > 0 {
		list := []api.AgentTextTool{}
		for _, one := range text.Tools {
			list = append(list, api.AgentTextTool{ToolId: one.ID, Name: one.Name, TakenAway: one.TakenAway, Program: one.Program, NeedsOwner: one.NeedsOwner})
		}
		shown.Tools = &list
	}
	shown.ToolsLeftOut = onlyTrue(text.ToolsLeftOut)
	return shown
}

// ReadSentText runs after the access check.
func (s server) ReadSentText(w http.ResponseWriter, r *http.Request, _, runID string) {
	text, err := s.runs.Sent(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, agentText(text))
}

// ReadRunLog runs after the access check.
func (s server) ReadRunLog(w http.ResponseWriter, r *http.Request, _, runID string, params api.ReadRunLogParams) {
	after, ok := readBefore(w, params.After)
	if !ok {
		return
	}
	lines, more, err := s.runs.Log(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, after)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.RunLog{Lines: []api.RunLogLine{}, More: more}
	for _, line := range lines {
		reply.Lines = append(reply.Lines, api.RunLogLine{
			Number: line.Number, HappenedAt: line.HappenedAt, Kind: api.RunLogLineKind(line.Kind), Text: line.Text, File: line.File,
			Added: line.Added, Removed: line.Removed, Failed: line.Failed, Cut: line.Cut,
		})
	}
	writeJSON(w, http.StatusOK, reply)
}

// ListRunChanges runs after the access check.
func (s server) ListRunChanges(w http.ResponseWriter, r *http.Request, _, runID string) {
	all, err := s.runs.Changes(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.RunChanges{State: api.RunChangesState(all.State), Files: []api.ChangedFile{}}
	if all.More > 0 {
		reply.More = &all.More
	}
	if all.MayDelete {
		reply.MayDelete = &all.MayDelete
	}
	for _, one := range all.Files {
		reply.Files = append(reply.Files, changedFile(one))
	}
	writeJSON(w, http.StatusOK, reply)
}

func changedFile(one runs.ChangedFile) api.ChangedFile {
	file := api.ChangedFile{
		Number: one.Number, Name: one.Name, Kind: api.ChangedFileKind(one.Kind), Added: one.Added, Removed: one.Removed, Hidden: one.Hidden, Executable: one.Executable,
	}
	if one.OldName != "" {
		file.OldName = &one.OldName
	}
	if one.Prepared {
		file.Prepared = &one.Prepared
	}
	if missing := api.ChangedFileMissing(one.Missing); missing != "" {
		file.Missing = &missing
	}
	return file
}

// ReadRunChange runs after the access check.
func (s server) ReadRunChange(w http.ResponseWriter, r *http.Request, _, runID, number string) {
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 || n > 1e6 {
		writeRunProblem(w, runs.ErrNotFound)
		return
	}
	one, err := s.runs.Change(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, n)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.RunChange{File: changedFile(one.ChangedFile), Parts: []api.ChangePart{}}
	for _, part := range one.Parts {
		reply.Parts = append(reply.Parts, api.ChangePart{OldStart: part.OldStart, NewStart: part.NewStart, Lines: append([]string{}, part.Lines...), Hidden: append([]int{}, part.Hidden...)})
	}
	writeJSON(w, http.StatusOK, reply)
}

// DeleteRunChanges runs after the access check.
func (s server) DeleteRunChanges(w http.ResponseWriter, r *http.Request, _, runID string) {
	err := s.runs.DeleteChanges(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	if errors.Is(err, runs.ErrNotYours) {
		writeJSON(w, http.StatusForbidden, api.Problem{Code: api.NotYours, Message: "Only the owner of the run's computer and owners of the workspace can delete this."})
		return
	}
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// StopRun runs after the access check.
func (s server) StopRun(w http.ResponseWriter, r *http.Request, _, runID string) {
	err := s.tickets.StopRun(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID)
	switch {
	case errors.Is(err, runs.ErrNotFound):
		writeRunProblem(w, err)
	case errors.Is(err, runs.ErrNotAllowed):
		writeJSON(w, http.StatusForbidden, api.Problem{Code: api.AgentNotAllowed, Message: "Only people who may use this agent can stop it."})
	case err != nil:
		writeTicketProblem(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// AnswerRun runs after the access check.
func (s server) AnswerRun(w http.ResponseWriter, r *http.Request, _, runID string) {
	var body api.NewRunAnswer
	if !readJSON(w, r, &body) {
		return
	}
	reply := runs.Reply{Question: body.Question, Text: body.Text}
	if body.MessageId != nil {
		reply.MessageID = *body.MessageId
	}
	err := s.runs.Answer(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, reply)
	if errors.Is(err, runs.ErrNotAllowed) {
		writeJSON(w, http.StatusForbidden, api.Problem{Code: api.AgentNotAllowed, Message: "Only people who may use this agent can answer it."})
		return
	}
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DecideRun runs after the access check.
func (s server) DecideRun(w http.ResponseWriter, r *http.Request, _, runID string) {
	var body api.NewRunDecision
	if !readJSON(w, r, &body) {
		return
	}
	decision := map[api.NewRunDecisionDecision]runs.Decision{
		api.NewRunDecisionDecisionRefuse: runs.RefuseIt, api.NewRunDecisionDecisionOnce: runs.AllowOnce, api.NewRunDecisionDecisionRun: runs.AllowForRun,
	}[body.Decision]
	err := s.runs.Decide(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, body.Question, decision)
	if errors.Is(err, runs.ErrNotAllowed) || errors.Is(err, runs.ErrNotTheOwner) {
		writeJSON(w, http.StatusForbidden, api.Problem{Code: api.NotYours, Message: "Only the owner of the computer can decide this."})
		return
	}
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AcceptRun runs after the access check.
func (s server) AcceptRun(w http.ResponseWriter, r *http.Request, _, runID string) {
	var body api.AcceptRunJSONRequestBody
	if !readJSON(w, r, &body) {
		return
	}
	err := s.tickets.AcceptRun(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, body.Commit)
	var no tickets.NotAcceptable
	switch {
	case errors.Is(err, runs.ErrNotFound):
		writeRunProblem(w, err)
	case errors.Is(err, runs.ErrNotAllowed):
		writeJSON(w, http.StatusForbidden, api.Problem{Code: api.AgentNotAllowed, Message: "Only people who may use this agent can accept its result."})
	case errors.As(err, &no):
		writeJSON(w, http.StatusConflict, api.Problem{Code: api.NotAcceptable, Message: string(no)})
	case err != nil:
		writeTicketProblem(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// SendToRun runs after the access check.
func (s server) SendToRun(w http.ResponseWriter, r *http.Request, _, runID string) {
	var body api.NewRunMessage
	if !readJSON(w, r, &body) {
		return
	}
	err := s.runs.Send(r.Context(), workspaceOf(r).ID, accountOf(r).ID, runID, body.MessageId, body.Text)
	switch {
	case errors.Is(err, runs.ErrNotAllowed):
		writeJSON(w, http.StatusForbidden, api.Problem{Code: api.AgentNotAllowed, Message: "Only people who may use this agent can send it a message."})
	case err != nil:
		writeRunProblem(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// The requests below come from a runner. A computer only ever learns about its own runs.

func (s server) knownComputer(w http.ResponseWriter, r *http.Request) (computers.Known, bool) {
	key, ok := runnerKey(w, r)
	if !ok {
		return computers.Known{}, false
	}
	computer, err := s.computers.Find(r.Context(), key)
	if err != nil {
		writeProblem(w, err)
	}
	return computer, err == nil
}

func questionFrom(number api.QuestionNumber) runs.Question {
	return runs.Question{Start: number.Start, Count: number.Count}
}

// ReportWork hears what a computer works on, and answers what must stop.
func (s server) ReportWork(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunnerReport
	if !ok || !readJSON(w, r, &body) {
		return
	}
	holds := runs.Holds{Question: questionFrom(body.Question), Runs: body.Runs, Claims: body.Claims, PausedUntil: body.PausedUntil}
	if body.Limits != nil {
		holds.Limits = &runs.Limits{Minutes: body.Limits.Minutes, Cost: body.Limits.Cost}
	}
	stop, waiting, err := s.runs.Hear(r.Context(), computer, holds)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	answers, err := s.answers.ToStop(r.Context(), computer, body.Answers)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.RunnerWork{Stop: append(append([]string{}, stop...), answers...), Waiting: waiting}
	for _, id := range body.Runs {
		sent, err := s.toPass(r.Context(), computer, id)
		if err != nil {
			writeRunProblem(w, err)
			return
		}
		if sent != nil {
			all := append(*orNew(reply.Messages), *sent...)
			reply.Messages = &all
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

// FindOldCopies says which copies a computer may remove.
func (s server) FindOldCopies(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunnerCopies
	if !ok || !readJSON(w, r, &body) {
		return
	}
	old, err := s.runs.Old(r.Context(), computer, body.Runs)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.OldCopies{Runs: old})
}

func orNew[T any](value *T) *T {
	if value == nil {
		return new(T)
	}
	return value
}

// toPass returns the messages for the agent of a run, or nil if there are none.
func (s server) toPass(ctx context.Context, computer computers.Known, runID string) (*[]api.RunMessageForAgent, error) {
	sent, err := s.runs.ToPass(ctx, computer, runID)
	if err != nil || len(sent) == 0 {
		return nil, err
	}
	all := []api.RunMessageForAgent{}
	for _, one := range sent {
		message := api.RunMessageForAgent{RunId: runID, Number: one.Number, Author: one.Author, Text: one.Text}
		if one.ChosenBy != "" {
			message.ChosenBy = &one.ChosenBy
		}
		all = append(all, message)
	}
	return &all, nil
}

// HeardByRun saves which messages an agent has.
func (s server) HeardByRun(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunHeard
	if !ok || !readJSON(w, r, &body) {
		return
	}
	if err := s.runs.Heard(r.Context(), computer, runID, body.Messages); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SaveProjectFile saves the project's own file with rules, before the agent gets it.
func (s server) SaveProjectFile(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunProjectFile
	if !ok || !readJSONUpTo(w, r, 4*bodyLimit, &body) {
		return
	}
	if err := s.runs.SaveProjectFile(r.Context(), computer, runID, body.Name, body.Text); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ClaimRun gives a computer the next run.
func (s server) ClaimRun(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunnerClaim
	if !ok || !readJSON(w, r, &body) {
		return
	}
	taken, err := s.runs.Take(r.Context(), computer, runs.Taking{
		Question: questionFrom(body.Question), Claim: body.Claim, Projects: body.Projects, Places: body.Places, GoesOn: body.GoesOn != nil && *body.GoesOn, Tools: toolsFrom(body.Tools),
	})
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	var reply api.ClaimedRun
	if taken != nil {
		name, err := s.runs.TicketName(r.Context(), *taken)
		if err != nil {
			writeRunProblem(w, err)
			return
		}
		text, err := s.runs.ForAgent(r.Context(), *taken)
		if err != nil {
			writeRunProblem(w, err)
			return
		}
		next, err := s.runs.Next(r.Context(), *taken)
		if err != nil {
			writeRunProblem(w, err)
			return
		}
		reply.Run = &api.RunForRunner{Number: taken.Number, Id: taken.ID, ProjectId: taken.ProjectID, Ticket: name, Text: agentText(text), Open: taken.State == runs.Working && !taken.Stopping, Minutes: next.Minutes, Cost: next.Cost, Tool: codingToAPI(taken.Tool), Model: taken.AskedModel, Level: api.ThinkingLevel(taken.AskedLevel),
			Stretch: &api.RunStretch{Number: taken.Stretch, Lines: next.Lines, MayAsk: next.MayAsk, Question: questionToAPI(next.Asked)}}
		if reply.Run.Messages, err = s.toPass(r.Context(), computer, taken.ID); err != nil {
			writeRunProblem(w, err)
			return
		}
		if taken.Stretch > 1 {
			reply.Run.Stretch.Seconds, reply.Run.Stretch.UsedSeconds = &next.Seconds, &next.Used
		}
		reply.Run.Workspace, reply.Run.Tokens = onlyTrue(taken.WorkspaceTools), onlyTrue(true)
		if next.GoesOn {
			reply.Run.Continues = &api.RunToContinue{Folder: next.Folder, Summary: next.Said}
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

// FetchRunSkill gives a computer one of the skills that the yes to its run was about.
func (s server) FetchRunSkill(w http.ResponseWriter, r *http.Request, runID, skillID string) {
	computer, ok := s.knownComputer(w, r)
	if !ok {
		return
	}
	number, err := s.runs.FetchSkill(r.Context(), computer, runID, skillID)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	name, content, err := s.skills.ForAgent(r.Context(), computer.WorkspaceID, skillID, number)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.SkillForRun{Name: name}
	if number > 0 {
		reply.Content = &api.SkillContent{Description: content.Description, Instructions: content.Instructions, Files: filesReply(content.Files)}
	}
	writeJSON(w, http.StatusOK, reply)
}

// FetchRunSecret gives a computer the value of one of the secrets that the yes to its run was about. This is
// the only answer of the server with such a value in it.
func (s server) FetchRunSecret(w http.ResponseWriter, r *http.Request, runID, name string) {
	computer, ok := s.knownComputer(w, r)
	if !ok {
		return
	}
	agentID, website, err := s.runs.FetchSecret(r.Context(), computer, runID, name)
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	reply := api.SecretForRun{Website: website}
	if agentID != "" {
		value, there, err := s.agents.SecretForRun(r.Context(), computer.WorkspaceID, agentID, computer.ID, name, website)
		if err != nil {
			writeProblem(w, err)
			return
		}
		if there {
			text := value.Reveal()
			reply.Value = &text
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

// ConfirmRun is the last question before an agent starts.
func (s server) ConfirmRun(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	if !ok {
		return
	}
	if err := s.runs.Confirm(r.Context(), computer, runID); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// logLimit is how much of a log a computer can send at once, in bytes.
const logLimit = 2 << 20

// AddRunLog saves what an agent did.
func (s server) AddRunLog(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.NewRunLog
	if !ok || !readJSONUpTo(w, r, logLimit, &body) {
		return
	}
	lines := []runs.LogLine{}
	for _, line := range body.Lines {
		lines = append(lines, runs.LogLine{
			Number: line.Number, HappenedAt: line.HappenedAt, Kind: string(line.Kind), Text: line.Text, File: line.File,
			Added: line.Added, Removed: line.Removed, Failed: line.Failed, Cut: line.Cut,
		})
	}
	if err := s.runs.AddLog(r.Context(), computer, runID, lines); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// changesLimit is how much of the changes a computer can send at once, in bytes.
const changesLimit = 2 << 20

// AddRunChanges saves what a run changed.
func (s server) AddRunChanges(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.NewRunChanges
	if !ok || !readJSONUpTo(w, r, changesLimit, &body) {
		return
	}
	piece := runs.Piece{Branch: body.Work.Branch, Commit: body.Work.Commit, Work: workFrom(body.Work), Shown: body.Shown, Last: body.Last, Lost: body.Lost != nil && *body.Lost}
	if body.More != nil {
		piece.More = *body.More
	}
	for _, one := range body.Files {
		change := runs.Change{ChangedFile: runs.ChangedFile{
			Number: one.File.Number, Name: one.File.Name, Kind: string(one.File.Kind), Added: one.File.Added, Removed: one.File.Removed, Executable: one.File.Executable,
			Prepared: one.File.Prepared != nil && *one.File.Prepared,
		}}
		if one.File.OldName != nil {
			change.OldName = *one.File.OldName
		}
		if one.File.Missing != nil {
			change.Missing = string(*one.File.Missing)
		}
		for _, part := range one.Parts {
			change.Parts = append(change.Parts, runs.Place{OldStart: part.OldStart, NewStart: part.NewStart, Lines: part.Lines, Hidden: part.Hidden})
		}
		piece.Files = append(piece.Files, change)
	}
	if err := s.runs.AddChanges(r.Context(), computer, runID, piece); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func workFrom(work api.RunWork) runs.Work {
	left := runs.Work{Folder: work.Folder, Saved: work.Saved, Files: work.Files, Hidden: work.Hidden, LeftOut: work.LeftOut, Hooks: work.Hooks, Unclear: work.Unclear}
	if work.Secret != nil {
		left.Secret = *work.Secret
	}
	left.SecretsLost = work.OnlyInFolder != nil && *work.OnlyInFolder == api.SecretsLost
	return left
}

func stretchOf(body api.RunResult) int {
	if body.Stretch == nil {
		return 1
	}
	return *body.Stretch
}

func resultFrom(body api.RunResult) runs.Result {
	result := runs.Result{
		Stretch: stretchOf(body), State: runs.State(body.State), Reason: body.Reason, Detail: body.Detail, Version: body.Version, Model: body.Model, Cost: body.Cost, CostKnown: body.CostKnown,
	}
	if used := body.Tokens; used != nil {
		result.Tokens = &runs.Tokens{Input: used.Input, Cached: used.Cached, Output: used.Output}
	}
	if work := body.Work; work != nil {
		result.Branch, result.Commit = work.Branch, work.Commit
		left := workFrom(*work)
		result.Work = &left
	}
	if sum := body.Summary; sum != nil {
		result.Summary = &runs.Summary{Said: sum.Said, Cut: sum.Cut, Ran: sum.Ran, ChangedAfter: sum.ChangedAfter}
		for _, one := range sum.Commands {
			result.Summary.Commands = append(result.Summary.Commands, runs.Command{Text: one.Text, Failed: one.Failed})
		}
	}
	return result
}

// endLimit is enough for the longest summary and all names, in bytes. A run whose end is refused never ends.
const endLimit = 512 << 10

// EndRun saves how a run ended.
func (s server) EndRun(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunResult
	if !ok || !readJSONUpTo(w, r, endLimit, &body) {
		return
	}
	if _, err := s.runs.End(r.Context(), computer, runID, resultFrom(body)); err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PauseRun saves that a run waits for a person, or that its computer couldn't go on yet.
func (s server) PauseRun(w http.ResponseWriter, r *http.Request, runID string) {
	computer, ok := s.knownComputer(w, r)
	var body api.RunPause
	if !ok || !readJSONUpTo(w, r, endLimit, &body) {
		return
	}
	var err error
	if asked := body.Question; asked != nil {
		question := runs.Asked{Kind: runs.KindQuestion, Text: asked.Text, Choices: asked.Choices}
		if asked.Kind != nil && *asked.Kind == api.NewRunQuestionKindCommand {
			question.Kind = runs.KindCommand
		}
		if asked.Kind != nil && *asked.Kind == api.NewRunQuestionKindAction && asked.Call != nil {
			question.Kind, question.Call = runs.KindAction, &runs.Called{Number: *asked.Call}
		}
		if asked.Reason != nil {
			question.Reason = *asked.Reason
		}
		_, err = s.runs.Pause(r.Context(), computer, runID, resultFrom(body.Result), question)
	} else if body.GoesOn != nil && *body.GoesOn {
		_, err = s.runs.GoOn(r.Context(), computer, runID, resultFrom(body.Result))
	} else {
		_, err = s.runs.Hold(r.Context(), computer, runID, stretchOf(body.Result), body.Result.Reason)
	}
	if err != nil {
		writeRunProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func questionToAPI(asked *runs.Asked) *api.RunQuestion {
	if asked == nil {
		return nil
	}
	shown := &api.RunQuestion{Number: asked.Number, Kind: api.RunQuestionKind(asked.Kind), Text: asked.Text, Choices: append([]string{}, asked.Choices...), AskedAt: asked.At}
	if asked.Kind != runs.KindQuestion {
		shown.Until, shown.ForRunAllowed = asked.Until, onlyTrue(asked.Kind == runs.KindCommand)
		if asked.Reason != "" {
			shown.Reason = &asked.Reason
		}
	}
	if call := asked.Call; call != nil {
		shown.Call = &api.AskedCall{Tool: call.Tool, Action: call.Action, Fields: call.Fields, Program: call.Program}
	}
	if part := asked.Answer; part != nil {
		shown.Answer = &api.RunAnswer{Text: part.Text, Author: part.Author, AnsweredAt: *part.SentAt}
		if part.ChosenBy != "" {
			shown.Answer.ChosenBy = &part.ChosenBy
		}
		if asked.Decision != "" {
			decision := api.RunAnswerDecision(asked.Decision)
			shown.Answer.Decision = &decision
		}
		if part.Gone != "" {
			gone := api.RunAnswerGone(part.Gone)
			shown.Answer.Gone = &gone
		}
	}
	return shown
}

// writeRunProblem knows the problems of runs, and leaves all others to writeProblem.
func writeRunProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	switch {
	case errors.Is(err, runs.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This run doesn't exist.")
	case errors.Is(err, runs.ErrOver):
		reply(http.StatusConflict, api.RunOver, "This action isn't available for this run. Check the ticket to see what happened.")
	case errors.Is(err, runs.ErrAnswered):
		text := "This question is no longer the newest one. Look at the ticket again."
		if first := new(runs.AnsweredError); errors.As(err, &first) {
			text = first.By + " has already answered this."
		}
		reply(http.StatusConflict, api.QuestionAnswered, text)
	case errors.Is(err, runs.ErrTimeIsOver):
		reply(http.StatusConflict, api.QuestionAnswered, "Nobody decided in time, so the command was refused.")
	case errors.Is(err, runs.ErrNeedsDecision):
		reply(http.StatusConflict, api.QuestionAnswered, "The agent asked for a command, not for an answer. The owner of the computer can allow or refuse it.")
	case errors.Is(err, runs.ErrInvalidDecision):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose whether to refuse the command, to allow it once, or to allow it for this run.")
	case errors.Is(err, runs.ErrMessageChanged):
		reply(http.StatusConflict, api.ReplyChanged, "This message has changed or is gone. Look at it again.")
	case errors.Is(err, runs.ErrInvalidAnswer):
		reply(http.StatusBadRequest, api.InvalidRequest, "Write an answer with up to 10,000 characters.")
	case errors.Is(err, runs.ErrInvalidMessage):
		reply(http.StatusBadRequest, api.InvalidRequest, "Only messages with up to 10,000 characters can be sent to an agent.")
	case errors.Is(err, runs.ErrTooManySent):
		reply(http.StatusConflict, api.TooManyMessages, "This run already got 20 messages. Wait until it has ended, and then send its work back.")
	case errors.Is(err, runs.ErrInvalidLookup), errors.Is(err, runs.ErrInvalidCall), errors.Is(err, runs.ErrNoQuestion), errors.Is(err, runs.ErrBadLimits), errors.Is(err, runs.ErrInvalidClaim), errors.Is(err, runs.ErrInvalidResult):
		reply(http.StatusBadRequest, api.InvalidRequest, "The request can't be read.")
	default:
		writeProblem(w, err)
	}
}

// codingToAPI leaves out Claude Code, as it was before there were others.
func codingToAPI(tool string) *api.CodingTool {
	if tool == "claude" {
		return nil
	}
	return new(api.CodingTool(tool))
}

func toolFrom(tool *api.CodingTool) string {
	if tool == nil {
		return "claude"
	}
	return string(*tool)
}

func toolsFrom(tools *[]api.CodingTool) (names []string) {
	if tools != nil {
		for _, one := range *tools {
			names = append(names, string(one))
		}
	}
	return names
}

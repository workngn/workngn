package httpapi

import (
	"net/http"
	"strconv"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/messages"
)

// Everything here runs after the access check, so the person belongs to the workspace.

func (s server) ListMessages(w http.ResponseWriter, r *http.Request, _, channelID string, params api.ListMessagesParams) {
	before, ok := readBefore(w, params.Before)
	if !ok {
		return
	}
	page, err := s.messages.List(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, before)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.MessagePage{Messages: messagesToAPI(page.Messages), Earlier: page.Earlier})
}

func (s server) SendMessage(w http.ResponseWriter, r *http.Request, _, channelID string) {
	var body api.NewMessage
	if !readJSON(w, r, &body) {
		return
	}
	sent, err := s.messages.SendWith(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, body.Id, body.Text, s.asking(r, body.Ask), idsOf(body.Files)...)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, messageToAPI(sent))
}

func (s server) EditMessage(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	var body api.MessageEdit
	if !readJSONUpTo(w, r, 2*bodyLimit, &body) { // it can hold the longest text twice
		return
	}
	edited, err := s.messages.EditFrom(r.Context(), workspaceOf(r).ID, channelID, messageID, accountOf(r).ID, body.Text, body.TextFrom)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, messageToAPI(edited))
}

func (s server) DeleteMessage(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	if err := s.messages.Delete(r.Context(), workspaceOf(r).ID, channelID, messageID, accountOf(r).ID); err != nil {
		writeProblem(w, err)
		return
	}
	s.sweepFiles(r)
	w.WriteHeader(http.StatusNoContent)
}

func (s server) ListReplies(w http.ResponseWriter, r *http.Request, _, channelID, messageID string, params api.ListRepliesParams) {
	before, ok := readBefore(w, params.Before)
	if !ok {
		return
	}
	thread, err := s.messages.Replies(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, messageID, before)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.Thread{
		First: messageToAPI(thread.First), Replies: messagesToAPI(thread.Messages), Earlier: thread.Earlier, Following: thread.Following,
	})
}

func (s server) SendReply(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	var body api.NewReply
	if !readJSON(w, r, &body) {
		return
	}
	alsoInChannel := body.AlsoInChannel != nil && *body.AlsoInChannel
	sent, err := s.messages.SendReplyWith(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, messageID, body.Id, body.Text, alsoInChannel, s.asking(r, body.Ask), idsOf(body.Files)...)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, messageToAPI(sent))
}

func (s server) FollowThread(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	s.follow(w, r, channelID, messageID, true)
}

func (s server) UnfollowThread(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	s.follow(w, r, channelID, messageID, false)
}

func (s server) follow(w http.ResponseWriter, r *http.Request, channelID, messageID string, following bool) {
	if err := s.messages.Follow(r.Context(), workspaceOf(r).ID, channelID, messageID, accountOf(r).ID, following); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) AddReaction(w http.ResponseWriter, r *http.Request, _, channelID, messageID, emoji string) {
	s.react(w, r, channelID, messageID, emoji, true)
}

func (s server) RemoveReaction(w http.ResponseWriter, r *http.Request, _, channelID, messageID, emoji string) {
	s.react(w, r, channelID, messageID, emoji, false)
}

func (s server) react(w http.ResponseWriter, r *http.Request, channelID, messageID, emoji string, wanted bool) {
	if err := s.messages.React(r.Context(), workspaceOf(r).ID, channelID, messageID, accountOf(r).ID, emoji, wanted); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readBefore reads the number that a page of messages ends before. Zero means the newest page.
func readBefore(w http.ResponseWriter, text *string) (before int64, ok bool) {
	if text == nil {
		return 0, true
	}
	before, err := strconv.ParseInt(*text, 10, 64)
	if err != nil || before < 1 {
		writeProblem(w, accounts.InvalidError{Message: "The request can't be read."})
		return 0, false
	}
	return before, true
}

func messagesToAPI(list []messages.Message) []api.Message {
	all := []api.Message{} // never null in the answer
	for _, message := range list {
		all = append(all, messageToAPI(message))
	}
	return all
}

// messageToAPI leaves out everything that doesn't apply to the message.
func messageToAPI(message messages.Message) api.Message {
	reply := api.Message{
		Id: message.ID, Number: message.Number, Text: message.Text, SentAt: message.SentAt, EditedAt: message.EditedAt,
		Author: api.Author{Id: message.AuthorID, Name: message.AuthorName}, LastReplyAt: message.LastReplyAt,
	}
	if message.Deleted {
		reply.Deleted = &message.Deleted
	}
	if message.ThreadID != "" {
		reply.ThreadId = &message.ThreadID
	}
	if message.AlsoInChannel {
		reply.AlsoInChannel = &message.AlsoInChannel
	}
	if message.ReplyCount > 0 {
		reply.ReplyCount = &message.ReplyCount
	}
	if message.Notice {
		reply.Notice = &message.Notice
	}
	if run := message.Run; run != nil {
		reply.Run = &api.MessageRun{Number: run.Number, TicketId: run.TicketID, ProjectId: run.ProjectID, Agent: api.Author{Id: run.AgentID, Name: run.AgentName}, StarterId: run.StarterID, OwnerId: run.OwnerID}
	}
	if asked := message.Asked; asked != nil {
		reply.Asked = &api.AskedAgent{Agent: api.Author{Id: asked.AgentID, Name: asked.AgentName}, State: api.AskedAgentState(asked.State)}
		if asked.Reason != "" {
			reply.Asked.Reason = &asked.Reason
		}
	}
	if answer := message.Answer; answer != nil && !message.Deleted {
		reply.Answer = &api.AnswerBase{
			Agent: api.Author{Id: answer.AgentID, Name: answer.AgentName}, OwnerId: answer.OwnerID, Branch: answer.Branch, Commit: answer.Commit,
			Seconds: answer.Seconds, Cost: answer.Cost, Cut: answer.Cut,
		}
		if answer.Project != "" {
			reply.Answer.Project = &answer.Project
		}
	}
	reply.ByAgent = onlyTrue(message.ByAgent)
	reply.Mentions, reply.Unreached = peopleToAPI(message.Mentions), peopleToAPI(message.Unreached)
	if len(message.Reactions) > 0 {
		reactions := []api.Reaction{}
		for _, reaction := range message.Reactions {
			reactions = append(reactions, api.Reaction{Emoji: reaction.Emoji, People: *peopleToAPI(reaction.People)})
		}
		reply.Reactions = &reactions
	}
	if len(message.Files) > 0 {
		list := []api.File{}
		for _, file := range message.Files {
			list = append(list, fileToAPI(file))
		}
		reply.Files = &list
	}
	return reply
}

// peopleToAPI returns nil for nobody, so that the answer leaves the list out.
func peopleToAPI(people []messages.Person) *[]api.Author {
	if len(people) == 0 {
		return nil
	}
	all := []api.Author{}
	for _, person := range people {
		all = append(all, api.Author{Id: person.ID, Name: person.Name})
	}
	return &all
}

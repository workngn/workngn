package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"workbench/internal/ai"
	"workbench/internal/api"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/secrets"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// Everything here runs after the access check. Only owners get further than that.

// ListAIServices also says whether the server can encrypt keys, so the page can explain what is missing.
func (s server) ListAIServices(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.ai.List(r.Context(), workspaceOf(r))
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	reply := api.AIServiceList{SecretsKey: api.Usable, Services: []api.AIService{}} // an empty list, never null
	switch problem := s.ai.SecretsProblem(); {
	case errors.Is(problem, secrets.ErrNoKey):
		reply.SecretsKey = api.Missing
	case problem != nil:
		reply.SecretsKey = api.Broken
	}
	for _, service := range list {
		reply.Services = append(reply.Services, aiServiceToAPI(service))
	}
	writeJSON(w, http.StatusOK, reply)
}

// ConnectAIService stores a service with its key. The key never comes back.
func (s server) ConnectAIService(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewAIService
	if !readJSON(w, r, &body) {
		return
	}
	service, err := s.ai.Connect(r.Context(), workspaceOf(r), accountOf(r).ID, ai.Company(body.Company), newAIKey(body.Address, body.Key, body.Paid))
	writeAIService(w, http.StatusCreated, service, err)
}

// ReplaceAIKey stores a new key, and for a compatible service also a new address.
func (s server) ReplaceAIKey(w http.ResponseWriter, r *http.Request, _, serviceID string) {
	var body api.NewAIKey
	if !readJSON(w, r, &body) {
		return
	}
	service, err := s.ai.Replace(r.Context(), workspaceOf(r), accountOf(r).ID, serviceID, newAIKey(body.Address, body.Key, body.Paid))
	writeAIService(w, http.StatusOK, service, err)
}

// RemoveAIService deletes a service and its key.
func (s server) RemoveAIService(w http.ResponseWriter, r *http.Request, _, serviceID string) {
	if err := s.ai.Remove(r.Context(), workspaceOf(r), accountOf(r).ID, serviceID); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// LoadAIModels asks the service. If it refuses, the reply is still good: it says what went wrong.
func (s server) LoadAIModels(w http.ResponseWriter, r *http.Request, _, serviceID string) {
	models, service, err := s.ai.Models(r.Context(), workspaceOf(r), accountOf(r).ID, serviceID)
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	reply := api.AIModels{Models: []api.AIModel{}, PricesFrom: ai.PricesFrom, Service: aiServiceToAPI(service)}
	for _, model := range models {
		reply.Models = append(reply.Models, aiModelToAPI(model))
	}
	writeJSON(w, http.StatusOK, reply)
}

// TestAIService asks a model one tiny question.
func (s server) TestAIService(w http.ResponseWriter, r *http.Request, _, serviceID string) {
	var body api.AITestRequest
	if !readJSON(w, r, &body) {
		return
	}
	service, err := s.ai.Try(r.Context(), workspaceOf(r), accountOf(r).ID, serviceID, body.Model)
	writeAIService(w, http.StatusOK, service, err)
}

// SetAIPrice stores what a model costs. Without a price, our own list counts again.
func (s server) SetAIPrice(w http.ResponseWriter, r *http.Request, _, serviceID string) {
	var body api.NewAIPrice
	if !readJSON(w, r, &body) {
		return
	}
	var price *ai.Price
	if body.Price != nil {
		price = &ai.Price{Input: ai.Money(body.Price.Input), Output: ai.Money(body.Price.Output)}
	}
	var saw *ai.SeenPrice
	if body.From != nil {
		saw = &ai.SeenPrice{}
		if seen := body.From.Price; seen != nil {
			saw.Price = &ai.Price{Input: ai.Money(seen.Input), Output: ai.Money(seen.Output)}
		}
	}
	model, err := s.ai.SetPrice(r.Context(), workspaceOf(r), accountOf(r).ID, serviceID, body.Model, price, saw)
	var changed *ai.PriceChangedError
	if errors.As(err, &changed) {
		now := aiModelToAPI(changed.Now)
		writeJSON(w, http.StatusConflict, api.AIPriceProblem{Code: string(api.ChangedMeanwhile), Model: &now,
			Message: "Someone changed this price in the meantime, so nothing was saved. Look at it, then save again."})
		return
	}
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, aiModelToAPI(model))
}

func aiModelToAPI(model ai.Model) api.AIModel {
	reply := api.AIModel{Name: model.Name, OwnPrice: model.Own}
	if model.Price != nil {
		reply.Price = &api.AIPrice{Input: int64(model.Price.Input), Output: int64(model.Price.Output)}
	}
	return reply
}

// SetAILimit changes the monthly limit of the workspace.
func (s server) SetAILimit(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewAILimit
	if !readJSON(w, r, &body) {
		return
	}
	err := s.ai.SetLimit(r.Context(), workspaceOf(r), accountOf(r).ID, ai.Money(body.Monthly), (*ai.Money)(body.From))
	var changed *ai.LimitChangedError
	if errors.As(err, &changed) {
		writeJSON(w, http.StatusConflict, api.AILimitProblem{Code: string(api.ChangedMeanwhile), Monthly: int64(changed.Now),
			Message: fmt.Sprintf("Someone changed the limit to %s in the meantime, so nothing was saved. Save again to use yours.", changed.Now.Down())})
		return
	}
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetAIUse shows an owner everyone's use, and a member only their own.
func (s server) GetAIUse(w http.ResponseWriter, r *http.Request, _ string, params api.GetAIUseParams) {
	month, ok := monthFrom(w, params.Month)
	if !ok {
		return
	}
	use, err := s.ai.Use(r.Context(), workspaceOf(r), accountOf(r).ID, month)
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	reply := api.AIUse{
		Month: use.Month.Format(monthFormat), Total: aiLineToAPI(use.Total),
		Models: aiLinesToAPI(use.Models), Services: aiLinesToAPI(use.Services),
	}
	for _, month := range use.Months {
		reply.Months = append(reply.Months, month.Format(monthFormat))
	}
	if use.Limit != nil { // only for owners
		limit, people := int64(*use.Limit), aiLinesToAPI(use.People)
		reply.Limit, reply.People = &limit, &people
	}
	writeJSON(w, http.StatusOK, reply)
}

func aiLinesToAPI(lines []ai.Line) []api.AIUseLine {
	list := make([]api.AIUseLine, len(lines)) // an empty list, never null
	for i, line := range lines {
		list[i] = aiLineToAPI(line)
	}
	return list
}

func aiLineToAPI(line ai.Line) api.AIUseLine {
	reply := api.AIUseLine{
		Name: line.Name, Requests: line.Requests, Unsettled: line.Unsettled, Overcounted: line.Overcounted,
		Input: line.Input, Output: line.Output, Cost: int64(line.Cost),
	}
	if line.Service != "" {
		reply.Service = &line.Service
	}
	if line.Removed {
		reply.Removed = &line.Removed
	}
	return reply
}

// GetAINotice tells an owner when 80% of the limit is used.
func (s server) GetAINotice(w http.ResponseWriter, r *http.Request, _ string) {
	notice, err := s.ai.Notice(r.Context(), workspaceOf(r), accountOf(r).ID)
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.AINotice{
		Show: notice.Show, Stopped: notice.Stopped, Month: notice.Month.Format(monthFormat), Used: int64(notice.Used), Limit: int64(notice.Limit),
	})
}

// CloseAINotice keeps the notice away from this owner until next month.
func (s server) CloseAINotice(w http.ResponseWriter, r *http.Request, _ string) {
	if err := s.ai.CloseNotice(r.Context(), workspaceOf(r), accountOf(r).ID); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetAISummaries is for every member, because everyone's text can go to the service. So is GetAIDrafts.
func (s server) GetAISummaries(w http.ResponseWriter, r *http.Request, _ string) {
	s.getAIChosen(w, r, ai.Summaries)
}

func (s server) GetAIDrafts(w http.ResponseWriter, r *http.Request, _ string) {
	s.getAIChosen(w, r, ai.Drafts)
}

func (s server) getAIChosen(w http.ResponseWriter, r *http.Request, kind ai.Kind) {
	use, err := s.ai.Chosen(r.Context(), workspaceOf(r), kind)
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	reply := api.AIChosen{On: use != nil}
	if use != nil {
		name := use.Service.Name()
		reply.ServiceId, reply.Service, reply.Model = &use.Service.ID, &name, &use.Model
	}
	writeJSON(w, http.StatusOK, reply)
}

// TurnOnAISummaries also changes the service or the model. So does TurnOnAIDrafts.
func (s server) TurnOnAISummaries(w http.ResponseWriter, r *http.Request, _ string) {
	s.turnOnAI(w, r, ai.Summaries)
}

func (s server) TurnOnAIDrafts(w http.ResponseWriter, r *http.Request, _ string) {
	s.turnOnAI(w, r, ai.Drafts)
}

func (s server) turnOnAI(w http.ResponseWriter, r *http.Request, kind ai.Kind) {
	var body api.NewAIChosen
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.ai.TurnOn(r.Context(), workspaceOf(r), accountOf(r).ID, kind, body.ServiceId, body.Model); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TurnOffAISummaries stops new summaries. One that is on its way still arrives. The same holds for drafts.
func (s server) TurnOffAISummaries(w http.ResponseWriter, r *http.Request, _ string) {
	s.turnOffAI(w, r, ai.Summaries)
}

func (s server) TurnOffAIDrafts(w http.ResponseWriter, r *http.Request, _ string) {
	s.turnOffAI(w, r, ai.Drafts)
}

func (s server) turnOffAI(w http.ResponseWriter, r *http.Request, kind ai.Kind) {
	if err := s.ai.TurnOff(r.Context(), workspaceOf(r), accountOf(r).ID, kind); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetAIPrivateChannels is for every member. It never says which channels use AI help.
func (s server) GetAIPrivateChannels(w http.ResponseWriter, r *http.Request, _ string) {
	allowed, err := s.ai.PrivateAllowed(r.Context(), workspaceOf(r))
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.AIPrivateChannels{Allowed: allowed})
}

func (s server) AllowAIPrivateChannels(w http.ResponseWriter, r *http.Request, _ string) {
	s.allowAIPrivate(w, r, true)
}

func (s server) ForbidAIPrivateChannels(w http.ResponseWriter, r *http.Request, _ string) {
	s.allowAIPrivate(w, r, false)
}

func (s server) allowAIPrivate(w http.ResponseWriter, r *http.Request, allow bool) {
	if err := s.ai.AllowPrivate(r.Context(), workspaceOf(r), accountOf(r).ID, allow); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) GetChannelAIHelp(w http.ResponseWriter, r *http.Request, _, channelID string) {
	here, err := s.ai.InChannel(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	reply := api.AIChannelHelp{Allowed: here.Allowed, Kinds: make([]api.AIKindHere, len(here.Kinds))}
	for i, one := range here.Kinds {
		reply.Kinds[i] = api.AIKindHere{Kind: api.AIKind(one.Kind), ServiceId: one.Service.ID, Service: one.Service.Name(), On: one.On}
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) TurnOnChannelAIHelp(w http.ResponseWriter, r *http.Request, _, channelID string) {
	var body api.NewAIChannelHelp
	if !readJSON(w, r, &body) {
		return
	}
	saw := map[ai.Kind]ai.Agreed{}
	for _, one := range body.Kinds {
		saw[ai.Kind(one.Kind)] = ai.Agreed{ServiceID: one.ServiceId, Name: one.Service}
	}
	if err := s.ai.TurnOnIn(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, saw); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) TurnOffChannelAIHelp(w http.ResponseWriter, r *http.Request, _, channelID string) {
	if err := s.ai.TurnOffIn(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID); err != nil {
		writeAIProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DraftTicket waits until the AI service has answered. It creates nothing.
func (s server) DraftTicket(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	var body api.NewAIDraft
	if !readJSON(w, r, &body) {
		return
	}
	draft, err := s.ai.Draft(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.ProjectId, channelID, messageID,
		ai.Agreed{ServiceID: body.Agreed.ServiceId, Name: body.Agreed.Service})
	if err != nil {
		writeAnswerProblem(w, err, ai.Drafts, workspaceOf(r).Role == workspaces.Owner)
		return
	}
	labels := draft.LabelIDs
	if labels == nil {
		labels = []string{} // an empty list, never null
	}
	writeJSON(w, http.StatusOK, api.AIDraft{
		Service: draft.Service, Model: draft.Model, Title: draft.Title, Description: draft.Description,
		Priority: api.TicketPriority(draft.Priority), LabelIds: labels,
		MessageIds: draft.MessageIDs, Messages: draft.Messages, SentMessages: draft.SentMessages, Outdated: draft.Outdated,
	})
}

// SummarizeThread waits until the AI service has answered.
func (s server) SummarizeThread(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	var body api.AIAgreed
	if !readJSON(w, r, &body) {
		return
	}
	summary, err := s.ai.Summarize(r.Context(), workspaceOf(r).ID, accountOf(r).ID, channelID, messageID, ai.Agreed{ServiceID: body.ServiceId, Name: body.Service})
	if err != nil {
		writeAnswerProblem(w, err, ai.Summaries, workspaceOf(r).Role == workspaces.Owner)
		return
	}
	writeSummary(w, summary)
}

// SummarizeChannel does the same for what is new in a channel.
func (s server) SummarizeChannel(w http.ResponseWriter, r *http.Request, _, channelID string) {
	var body api.NewAICatchUp
	if !readJSON(w, r, &body) {
		return
	}
	summary, err := s.ai.CatchUp(r.Context(), workspaceOf(r).ID, accountOf(r).ID, channelID, body.After, ai.Agreed{ServiceID: body.Agreed.ServiceId, Name: body.Agreed.Service})
	if err != nil {
		writeAnswerProblem(w, err, ai.Summaries, workspaceOf(r).Role == workspaces.Owner)
		return
	}
	writeSummary(w, summary)
}

func writeSummary(w http.ResponseWriter, summary ai.Summary) {
	writeJSON(w, http.StatusOK, api.AISummary{
		Service: summary.Service, Model: summary.Model,
		About: aiPointsToAPI(summary.About), Decided: aiPointsToAPI(summary.Decided), Open: aiPointsToAPI(summary.Open),
		MessageIds: summary.MessageIDs, Replies: summary.Replies, SentReplies: summary.SentReplies, Outdated: summary.Outdated,
	})
}

func aiPointsToAPI(points []ai.Point) []api.AIPoint {
	list := make([]api.AIPoint, len(points)) // an empty list, never null
	for i, point := range points {
		list[i].Text = point.Text
		for _, source := range point.Sources {
			list[i].Sources = append(list[i].Sources, api.AISource{MessageId: source.MessageID, Author: source.Author, SentAt: source.SentAt})
		}
	}
	return list
}

// writeAnswerProblem speaks to the person who asked. Only an owner can change the limit, the model or
// the key, so everyone else hears whom to ask.
func writeAnswerProblem(w http.ResponseWriter, err error, kind ai.Kind, isOwner bool) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	raise, price, look := "An owner can raise it. Otherwise, try again next month.", "Ask an owner to enter the price.", "Ask an owner to look at the AI help page."
	if isOwner {
		raise, price, look = "You can raise it on the AI help page. Otherwise, try again next month.", "Enter the price on the AI help page.", "Look at the AI help page."
	}
	var none *ai.NoAnswer
	var full *ai.LimitError
	thing, off, no := kind.One(), api.AiSummariesOff, api.AiNoSummary // the word is "summary" or "draft"
	if kind == ai.Drafts {
		off, no = api.AiDraftsOff, api.AiNoDraft
	}
	cost := ""
	if errors.As(err, new(*ai.WastedError)) {
		cost = " It may have cost money."
	}
	switch {
	case errors.As(err, &none):
		slog.Warn("AI help failed", "problem", none.Problem)
		reply(http.StatusConflict, no, none.Words(isOwner))
	case errors.As(err, &full) && full.Left == 0:
		reply(http.StatusConflict, api.AiLimitReached, "This month's limit for AI help is reached, so nothing was sent. "+raise)
	case errors.As(err, &full):
		reply(http.StatusConflict, api.AiLimitReached, fmt.Sprintf(
			"This could cost up to %s, and only %s of this month's limit for AI help is left. So nothing was sent. %s",
			full.Highest.Up(), full.Left.Down(), raise))
	case errors.Is(err, ai.ErrNoPrice):
		reply(http.StatusConflict, api.AiNoPrice, "We have no price for this model, so nothing was sent. "+price)
	case errors.Is(err, ai.ErrOff):
		reply(http.StatusConflict, off, "An owner has turned this off, so nothing was sent.")
	case errors.Is(err, ai.ErrOtherService):
		reply(http.StatusConflict, api.AiServiceChanged, "An owner has changed the AI service, so nothing was sent. Look at the new one, then decide again.")
	case errors.Is(err, ai.ErrPrivate):
		reply(http.StatusConflict, api.AiPrivateChannel, "AI help is off in this private channel, so nothing was sent.")
	case errors.Is(err, ai.ErrNothing) && kind == ai.Summaries:
		reply(http.StatusBadRequest, api.InvalidRequest, "There is nothing to summarize yet.")
	case errors.Is(err, ai.ErrNothing):
		reply(http.StatusBadRequest, api.InvalidRequest, "Nobody wrote anything in this thread yet.")
	case errors.Is(err, ai.ErrTooLong):
		reply(http.StatusBadRequest, api.InvalidRequest, "The messages are too long for a "+thing+".")
	case errors.Is(err, ai.ErrMessageGone):
		reply(http.StatusConflict, api.AiMessageDeleted, "Someone deleted a message while the AI read it, so the "+thing+" was thrown away."+cost+" Ask again for a new one.")
	case errors.Is(err, ai.ErrThreadChanged):
		reply(http.StatusConflict, api.AiThreadChanged, "Someone just changed something that the AI would get, so nothing was sent. Ask again.")
	case errors.Is(err, ai.ErrStopping):
		reply(http.StatusServiceUnavailable, api.ServerStopping, "The server is restarting, so there is no "+thing+"."+cost+" Try again in a moment.")
	case errors.Is(err, ai.ErrCostNotSaved):
		logRequestFailure(w, err)
		reply(http.StatusInternalServerError, api.ServerError, "Something went wrong on the server, so there is no "+thing+"."+cost+" Try again later.")
	case errors.Is(err, ai.ErrAnswerRunning):
		reply(http.StatusTooManyRequests, api.AiBusy, "You already wait for an answer from the AI. Try again when it's there.")
	case errors.Is(err, ai.ErrAnswersHere):
		reply(http.StatusTooManyRequests, api.AiBusy, "Others in this workspace are waiting for the AI right now. Try again in a few minutes.")
	case errors.Is(err, ai.ErrTooManyAnswers):
		reply(http.StatusTooManyRequests, api.AiBusy, "Too many people are waiting for the AI right now. Try again in a few minutes.")
	case errors.Is(err, secrets.ErrNoKey), errors.Is(err, secrets.ErrBrokenKey), errors.Is(err, secrets.ErrCannotOpen):
		reply(http.StatusConflict, api.SecretsKeyProblem, "The server can't read the key of the AI service, so nothing was sent. "+look)
	case kind == ai.Drafts && isTicketProblem(err):
		writeTicketProblem(w, err)
	default:
		writeAIProblem(w, err)
	}
}

// isTicketProblem reports whether the thread can't become a ticket in that project at all.
func isTicketProblem(err error) bool {
	for _, one := range []error{projects.ErrNotFound, tickets.ErrHasTicket, tickets.ErrOtherPeople, messages.ErrIsReply} {
		if errors.Is(err, one) {
			return true
		}
	}
	return false
}

// newAIKey hides the key at once, before anything can log it.
func newAIKey(address *string, key string, paid *bool) ai.NewKey {
	entered := ai.NewKey{Key: secrets.NewText(key), Paid: paid != nil && *paid}
	if address != nil {
		entered.Address = *address
	}
	return entered
}

func writeAIService(w http.ResponseWriter, status int, service ai.Service, err error) {
	if err != nil {
		writeAIProblem(w, err)
		return
	}
	writeJSON(w, status, aiServiceToAPI(service))
}

func aiServiceToAPI(service ai.Service) api.AIService {
	reply := api.AIService{
		Id: service.ID, Company: api.AICompany(service.Company), Name: service.Name(),
		KeyAddedBy: service.AddedBy, KeyAddedAt: service.AddedAt, KeyReadable: service.Readable,
	}
	if service.Address != "" {
		reply.Address = &service.Address
	}
	if test := service.Test; test != nil {
		reply.LastTest = &api.AITest{At: test.At, Works: test.Problem == ai.Works}
		if test.Model != "" {
			reply.LastTest.Model = &test.Model
		}
		if words := test.Problem.Words(service.Name()); words != "" {
			reply.LastTest.Message = &words
		}
	}
	return reply
}

// writeAIProblem turns the errors of this part into replies, and leaves the others to writeProblem.
func writeAIProblem(w http.ResponseWriter, err error) {
	reply := func(status int, code api.ProblemCode, message string) {
		writeJSON(w, status, api.Problem{Code: code, Message: message})
	}
	var full *ai.LimitError
	switch {
	case errors.As(err, &full):
		reply(http.StatusConflict, api.AiLimitReached, fmt.Sprintf(
			"This could cost up to %s, and only %s of this month's limit of %s is left. Raise the limit, choose a cheaper model, or wait for the next month.",
			full.Highest.Up(), full.Left.Down(), full.Limit.Down()))
	case errors.Is(err, ai.ErrNoPrice):
		reply(http.StatusConflict, api.AiNoPrice, "We don't know what this model costs. Enter its price first, so that it counts for the monthly limit.")
	case errors.Is(err, ai.ErrNotAllowed):
		reply(http.StatusConflict, api.AiPrivateChannel, "No owner allows AI help in private channels any more, so it stays off here.")
	case errors.Is(err, ai.ErrOtherService): // only when someone turns AI help on in a channel
		reply(http.StatusConflict, api.AiServiceChanged, "An owner has just changed the AI help of this workspace, so it stays off here. Look at the new one, then decide again.")
	case errors.Is(err, ai.ErrPublic):
		reply(http.StatusBadRequest, api.InvalidRequest, "This channel is public, so it has no switch of its own.")
	case errors.Is(err, ai.ErrInvalidPrice):
		reply(http.StatusBadRequest, api.InvalidRequest, "A price must be between $0 and $10,000 for a million tokens.")
	case errors.Is(err, ai.ErrInvalidLimit):
		reply(http.StatusBadRequest, api.InvalidRequest, "The limit must be between $0 and $1,000,000.")
	case errors.Is(err, ai.ErrInvalidCompany):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose Anthropic, OpenAI, Google or a compatible service.")
	case errors.Is(err, ai.ErrInvalidKey):
		reply(http.StatusBadRequest, api.InvalidRequest, "That can't be a key. Copy the whole key, without spaces or line breaks in it.")
	case errors.Is(err, ai.ErrInvalidModel):
		reply(http.StatusBadRequest, api.InvalidRequest, "Choose a model from the list.")
	case errors.Is(err, ai.ErrInvalidAddress):
		reply(http.StatusBadRequest, api.InvalidRequest, "The address must look like https://ai.example.com/v1, without a password or a question mark in it.")
	case errors.Is(err, ai.ErrUnsafeAddress):
		reply(http.StatusBadRequest, api.InvalidRequest, ai.UnsafeAddressWords)
	case errors.Is(err, ai.ErrNotPaid):
		reply(http.StatusBadRequest, api.InvalidRequest, "Confirm that this key belongs to a paid Google account. With a free key, Google may use the text and people may read it.")
	case errors.Is(err, ai.ErrConnected):
		reply(http.StatusConflict, api.AiServiceConnected, "This service is already connected. Replace its key instead.")
	case errors.Is(err, ai.ErrNotFound):
		reply(http.StatusNotFound, api.NotFound, "This service isn't connected any more.")
	case errors.Is(err, ai.ErrKeyChanged):
		reply(http.StatusConflict, api.AiKeyChanged, "Someone replaced the key during the test. Test it again.")
	case errors.Is(err, ai.ErrOneAtATime):
		reply(http.StatusTooManyRequests, api.AiBusy, "You already have a test running. Wait until it ends, then try again.")
	case errors.Is(err, ai.ErrTooManyTests):
		reply(http.StatusTooManyRequests, api.AiBusy, "Too many people are testing AI services right now. Try again in a few minutes.")
	case errors.Is(err, ai.ErrTestsHere):
		reply(http.StatusTooManyRequests, api.AiBusy, "Others in this workspace are testing AI services right now. Try again in a few minutes.")
	case errors.Is(err, ai.ErrStopping):
		reply(http.StatusServiceUnavailable, api.ServerStopping, "The server is restarting. Try again in a moment.")
	default:
		writeProblem(w, err)
	}
}

package httpapi

import (
	"net/http"

	"workbench/internal/answers"
	"workbench/internal/api"
	"workbench/internal/messages"
)

// asking returns what a new message also does if it asks an agent, or nil.
func (s server) asking(r *http.Request, ask *api.AskAgent) messages.AlsoDo {
	if ask == nil {
		return nil
	}
	return s.answers.Asking(workspaceOf(r).ID, accountOf(r).ID, answers.Ask{AgentID: ask.AgentId, ProjectID: ask.ProjectId, ComputerID: ask.ComputerId})
}

// ListAgentsToAsk runs after the access check.
func (s server) ListAgentsToAsk(w http.ResponseWriter, r *http.Request, _, channelID string) {
	list, err := s.answers.Offers(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.AgentsToAsk{Agents: []api.AgentToAsk{}, Minutes: answers.MostMinutes, Cost: answers.MostCost}
	for _, one := range list {
		shown := api.AgentToAsk{Id: one.ID, Name: one.Name, OwnerName: one.OwnerName, ComputerId: one.ComputerID, ComputerName: one.ComputerName, Online: s.computers.IsOpen(one.ComputerID)}
		shown.Projects = []api.ProjectToRead{} // never null
		for _, project := range one.Projects {
			shown.Projects = append(shown.Projects, api.ProjectToRead{Id: project.ID, Name: project.Name})
		}
		if one.Problem != "" {
			problem := api.AgentToAskProblem(one.Problem)
			shown.Problem = &problem
		}
		reply.Agents = append(reply.Agents, shown)
	}
	writeJSON(w, http.StatusOK, reply)
}

// The two below come from a runner. A computer only ever learns about questions to its own agents.

// TakeQuestion gives a computer the next question.
func (s server) TakeQuestion(w http.ResponseWriter, r *http.Request) {
	computer, ok := s.fromComputer(w, r)
	var body api.QuestionClaim
	if !ok || !readJSON(w, r, &body) {
		return
	}
	question, err := s.answers.Take(r.Context(), computer, body.Projects)
	if err != nil {
		writeProblem(w, err)
		return
	}
	var reply api.TakenQuestion
	if question != nil {
		reply.Answer = &api.QuestionForRunner{
			Id: question.ID, ProjectId: question.ProjectID, Instructions: question.Instructions, Thread: []api.QuestionMessage{}, LeftOut: question.LeftOut,
		}
		for _, line := range question.Thread {
			reply.Answer.Thread = append(reply.Answer.Thread, api.QuestionMessage{Author: line.Author, SentAt: line.SentAt, Text: line.Text})
		}
	}
	writeJSON(w, http.StatusOK, reply)
}

// EndAnswer takes the answer.
func (s server) EndAnswer(w http.ResponseWriter, r *http.Request, answerID string) {
	computer, ok := s.fromComputer(w, r)
	var body api.ChatAnswerResult
	if !ok || !readJSON(w, r, &body) {
		return
	}
	result := answers.Result{
		Answered: body.State == api.ChatAnswered, Text: body.Text, Branch: body.Branch, Commit: body.Commit, Reason: body.Reason,
		Cut: body.Cut, Cost: body.Cost, CostKnown: body.CostKnown,
	}
	if err := s.answers.End(r.Context(), computer, answerID, result); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

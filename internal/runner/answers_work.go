package runner

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

// questions fetches questions from channels and sends the answers. It shares the place of an agent: the
// computer never answers beside a run. It asks only for projects whose rules allow answers, so without such
// a rule the server never hears of it.
//
// Nothing here is kept on the disk. If the runner is killed, the server hands the same question out again,
// and the count of what answers cost knows that it was paid for already.
type questions struct {
	server   server
	projects func() ([]string, error) // where answers are allowed right now
	answer   func(ctx context.Context, ask asking) (chatAnswer, error)
	say      func(format string, args ...any)
	busy     func(what ...string) // tells the desktop app who works. Nil without one
	clear    func() error         // removes what earlier answers left. An error means that a program may still work

	id, of string // the question in work, and its project
	stop   context.CancelCauseFunc
	over   chan api.ChatAnswerResult
	result *api.ChatAnswerResult // of id, until the server has it
	left   string                // why nothing can start, so that we say it once
}

// Why we stopped an answer.
var (
	errStoppedByServer = errors.New("the server stopped the answer")
	errRunnerStops     = errors.New("the runner stops, or doesn't hear the server any more")
	errAnswersOff      = errors.New("the computer's rules don't allow answers in channels for this project")
)

// answerProjects returns the projects whose folder can be used and whose rules allow answers.
func (r *Runner) answerProjects() (ids []string, err error) {
	if r.real && !triedAnswers {
		return nil, nil
	}
	usable, err := r.Projects()
	if err != nil {
		return nil, err
	}
	computer, err := r.connectedComputer()
	if err != nil {
		return nil, err
	}
	list, err := r.store.loadFolders(*computer)
	for _, one := range list {
		if one.Rules.allowAnswers() && slices.Contains(usable, one.ProjectID) {
			ids = append(ids, one.ProjectID)
		}
	}
	return ids, err
}

// allowAnswers is false without rules, and without a branch, because then it isn't clear what may be read.
func (now *rules) allowAnswers() bool { return now != nil && now.Answers && now.From != "" }

// working says if a question is taken and its end isn't told yet. Without questions, it's always no.
func (q *questions) working() bool { return q != nil && q.id != "" }

// ids is what the server hears about them.
func (q *questions) ids() []string {
	if !q.working() {
		return nil
	}
	return []string{q.id}
}

// done brings the result of the question in work.
func (q *questions) done() <-chan api.ChatAnswerResult {
	if q == nil {
		return nil
	}
	return q.over
}

func (q *questions) ended(result api.ChatAnswerResult) { q.result = &result }

func (q *questions) end(why error) {
	if q.working() && q.stop != nil {
		q.stop(why)
	}
}

// check stops the answer if its project's owner doesn't allow it any more. If that can't be read, it is a no.
func (q *questions) check() {
	if q.working() && q.result == nil && !q.allowed() {
		q.end(errAnswersOff)
	}
}

func (q *questions) allowed() bool {
	projects, err := q.projects()
	return err == nil && slices.Contains(projects, q.of)
}

// free says if nothing of an earlier answer works any more. Otherwise neither an answer nor a run may start.
func (q *questions) free() bool {
	if q == nil || q.clear == nil {
		return true
	}
	problem := ""
	if err := q.clear(); err != nil {
		problem = visible.Text(err.Error())
	}
	if problem != "" && problem != q.left {
		q.say("Agents can't start, because an earlier answer may not have ended: %s.\n", problem)
	}
	q.left = problem
	return problem == ""
}

// take asks for a question, and begins to answer it. A question that nobody can answer is ended at once.
func (q *questions) take(ctx context.Context) (taken bool, err error) {
	if q == nil {
		return false, nil
	}
	projects, err := q.projects()
	if err != nil || len(projects) == 0 {
		return false, err
	}
	var reply api.TakenQuestion
	if err := q.server.ask(ctx, "POST", "/api/v1/runner/answers/take", api.QuestionClaim{Projects: projects}, http.StatusOK, &reply); err != nil {
		return false, err
	}
	if reply.Answer == nil {
		return false, nil
	}
	todo := *reply.Answer
	if !uuidText.MatchString(todo.Id) {
		return false, errNotWorkbench
	}
	ask := asking{ID: todo.Id, ProjectID: todo.ProjectId, Instructions: todo.Instructions, LeftOut: todo.LeftOut}
	for _, one := range todo.Thread {
		ask.Thread = append(ask.Thread, said{Author: one.Author, SentAt: one.SentAt, Text: one.Text})
	}
	inside, stop := context.WithCancelCause(ctx)
	q.id, q.of, q.stop, q.over = todo.Id, todo.ProjectId, stop, make(chan api.ChatAnswerResult, 1)
	q.say("An agent answers a question from a channel.\n")
	q.works("a question in a channel")
	go func(over chan<- api.ChatAnswerResult) {
		defer stop(nil)
		began := time.Now()
		got, err := q.answer(inside, ask)
		if err != nil {
			q.say("The agent didn't answer: %s.\n", visible.Text(err.Error()))
		}
		over <- resultOf(got, err, context.Cause(inside), time.Since(began))
	}(q.over)
	return true, nil
}

// resultOf says how it went, without a path or anything else that an error may hold.
func resultOf(got chatAnswer, err, stopped error, took time.Duration) api.ChatAnswerResult {
	result := api.ChatAnswerResult{Cost: got.Cost, CostKnown: got.Known, Seconds: int(took.Seconds())}
	if err == nil {
		result.State = api.ChatAnswered
		result.Text, result.Cut = strings.ToValidUTF8(got.Text, ""), got.Cut
		result.Branch, result.Commit = got.From, got.Commit
		return result
	}
	result.State, result.Reason = api.ChatFailed, "failed"
	var why noAnswer
	switch {
	case errors.Is(stopped, errStoppedByServer):
		result.State, result.Reason = api.ChatStopped, ""
	case errors.Is(stopped, errAnswersOff):
		result.Reason = "off"
	case stopped != nil:
		result.Reason = "runner-stopped"
	case errors.As(err, &why):
		result.Reason = why.reason
	}
	return result
}

// noAnswer is an error with the word that the server gets for it.
type noAnswer struct {
	reason string
	error
}

func (n noAnswer) Unwrap() error { return n.error }

func reasonOf(end tool.End) string {
	switch end.Reason {
	case tool.TimeLimit:
		return "time"
	case tool.CostLimit:
		return "cost"
	case tool.WrongStart: // another tool, or a look outside of the project
		return "looked-outside"
	default:
		return "failed"
	}
}

// tell sends the end of the last question. After a clear no, nobody wants to hear it any more. The answer
// may have waited for the server, so the rules are asked once more.
func (q *questions) tell(ctx context.Context) error {
	if !q.working() || q.result == nil {
		return nil
	}
	if q.result.State == api.ChatAnswered && !q.allowed() {
		q.result = &api.ChatAnswerResult{State: api.ChatFailed, Reason: "off", Cost: q.result.Cost, CostKnown: q.result.CostKnown, Seconds: q.result.Seconds}
	}
	err := q.server.ask(ctx, "POST", "/api/v1/runner/answers/"+q.id+"/end", q.result, http.StatusNoContent, nil)
	if err != nil && !refusedWith(err, api.RunOver) && !refusedWith(err, api.NotFound) && !refusedWith(err, api.InvalidRequest) {
		return err
	}
	q.id, q.of, q.stop, q.result = "", "", nil, nil
	q.works() // only now, because the answer is nowhere else, and the app may quit after it
	if refusedWith(err, api.RunOver) {
		return nil // it was stopped or deleted in the meantime
	}
	return err
}

func (q *questions) works(what ...string) {
	if q.busy != nil {
		q.busy(what...)
	}
}

// last stops the answer at the end of the runner, and waits for it.
func (q *questions) last() {
	if q.working() && q.result == nil {
		q.end(errRunnerStops)
		q.ended(<-q.over)
	}
}

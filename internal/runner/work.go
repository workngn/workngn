package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/keyplaces"
	"workbench/internal/runner/localtools"
	"workbench/internal/runner/process"
	"workbench/internal/runner/tool"
	"workbench/internal/runner/workspace"
	"workbench/internal/visible"
)

const (
	askEvery = 30 * time.Second // what there is to do. The server also says when to ask sooner
	// alone is how long an agent may work without a word from the server. The server gives up after
	// 6 minutes. Until then the agent must have ended, also if a request hangs or it needs force.
	alone = 4 * time.Minute
)

// agent is a started run of a coding tool.
type agent interface {
	Events() <-chan tool.Event
	Say(id, text string) error // a message to the working agent
	End() tool.End
	Stop()
}

// memory is what must survive a crash. It is written before anything that it is about happens.
type memory struct {
	Start int64  `json:"start"` // how often the runner was started
	Claim string `json:"claim"` // the number that we ask for the next run with
	Run   string `json:"run"`   // the run that has perhaps started. It never starts again
	// Stretch is which start of the run this is. 0 means the first, for a server that doesn't count them.
	Stretch int `json:"stretch,omitempty"`
	// Pause is what the server has to hear about a run that can go on later. It's here before the server
	// hears it. So after a crash, the run isn't taken for an interrupted one.
	Pause *api.RunPause `json:"pause,omitempty"`
	// Tokens says that the server keeps the tokens of this run. One from before would refuse the whole result.
	Tokens bool `json:"tokens,omitempty"`
	// Counts is true once this computer has a file with what agents cost. From then on it must be there.
	Counts bool `json:"counts"`
}

// name is what this computer calls the run in there. See localName.
func (m memory) name() string { return stretchName(m.Run, m.Stretch) }

// localName is the name of a start of a run on this computer: for its folder, its programs, its copy and
// its cost. Each stretch has its own, so nothing of an earlier one counts as proof for a later one.
func localName(run api.RunForRunner) string {
	if run.Stretch == nil {
		return run.Id
	}
	return stretchName(run.Id, run.Stretch.Number)
}

// runOf takes such a name apart again.
func runOf(name string) (run string, stretch int, ok bool) {
	run, stretch = name, 1
	if len(name) > 36 { // longer than an ID
		run = name[:36]
		stretch, _ = strconv.Atoi(strings.TrimPrefix(name[36:], "-"))
	}
	return run, stretch, uuidText.MatchString(run) && stretchName(run, stretch) == name
}

func stretchName(run string, stretch int) string {
	if stretch < 2 {
		return run
	}
	return fmt.Sprintf("%s-%d", run, stretch)
}

// worker takes the runs of this computer's agents, one at a time, and tells the server how they end.
type worker struct {
	server   server
	folder   string                   // our own, with a file for the memory and a folder for each run
	projects func() ([]string, error) // where agents may work right now
	forClaim func() ([]string, error) // the same, and those whose folder is gone, so that the ticket can say it
	wake     <-chan struct{}
	chosen   <-chan struct{} // the owner chose other limits. Nil if nobody looks
	begin    func(ctx context.Context, folder string, run api.RunForRunner, log *journal) (agent, error)
	keep     func(run string) *api.RunWork // saves the work and removes our own folder of the run
	say      func(format string, args ...any)
	send     func(ctx context.Context) // tells the server what the saved runs changed
	tidy     func(ctx context.Context) // removes old copies
	requests requests                  // for commands
	approves func(project string) bool // whether its owner can allow commands on the page
	busy     func(tickets ...string)   // tells the desktop app on which tickets agents work now
	tools    func() []api.CodingTool   // the coding tools that can start now. nil for only Claude Code

	memory memory
	count  int64
	now    agent              // nil if none works
	of     string             // the project that it works on
	with   api.CodingTool     // its coding tool
	taken  bool               // the approval of its folder was taken back, so it was stopped
	log    *journal           // of memory.Run. Nil after a crash
	over   chan tool.End      // how it ended
	result *api.RunResult     // of memory.Run, until the server has it
	heard  time.Time          // when the server last answered
	clean  func(string) error // ends what a run left behind
	pause  func() <-chan time.Time
	alone  time.Duration
	spent  *spending  // what the runs of today cost
	paused bool       // the limit for today is reached, and we said so
	chat   *questions // from channels. Nil if this computer never answers any
}

func (r *Runner) spending() *spending {
	return &spending{path: filepath.Join(r.store.folder, "spending.json"), now: time.Now}
}

// startWork begins to look for work, and returns a function that waits until no agent works any more.
// It stops them when ctx ends.
func (r *Runner) startWork(ctx context.Context, server server) (wait func()) {
	pretend := tool.Pretend()
	if pretend == "" && !r.real {
		r.say("This version can't start Claude Code yet, so agents can't work on this computer.\n")
		return func() {}
	}
	w := &worker{server: server, folder: r.store.folder, wake: r.wake, say: r.say, busy: r.tellWork, projects: r.Projects, forClaim: r.claimProjects, alone: alone,
		spent:    r.spending(),
		requests: requests{filepath.Join(r.store.folder, "requests")}, approves: r.approves, tools: r.startsHere,
		clean: cleanUp, pause: func() <-chan time.Time { return time.After(askEvery) },
	}
	desk, err := r.desk(w.home, server.key)
	if err != nil {
		r.say("Agents can't work on this computer: %s.\n", err)
		return func() {}
	}
	desk.saveProject = savesProject(server)
	begin := r.beginner(pretend, server, desk)
	w.begin = func(ctx context.Context, home string, run api.RunForRunner, log *journal) (agent, error) {
		r.runBegins()
		return begin(ctx, home, run, log)
	}
	w.keep = desk.keep
	changes := &sender{desk: desk, folder: filepath.Join(r.store.folder, "sent"), home: r.home, done: map[string]bool{}}
	w.send = func(ctx context.Context) { changes.send(ctx, server) }
	old := &remover{desk: desk, server: server, stays: map[string]bool{}}
	tidyMemory := desk.memoryTidier()
	w.tidy = func(ctx context.Context) {
		old.remove(ctx)
		tidyMemory()
	}
	answers := &answerer{Runner: r, pretend: pretend, key: server.key, copies: desk.copies, spent: w.spent}
	w.chat = &questions{server: server, projects: r.answerProjects, answer: answers.answer, clear: answers.clearAnswers, say: r.say, busy: r.tellWork}
	ctx, stop := context.WithCancel(ctx)
	w.chosen = w.spent.watch(ctx, 2*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		desk.again()
		w.requests.tidy()
		if err := w.work(ctx); err != nil {
			r.say("Agents can't work on this computer now: %s.\n", err)
		}
	}()
	return func() { stop(); <-done }
}

// runBegins has the page learn which programs are there now. A coding tool can update itself while this program
// stays open, and then the page would name the version of yesterday.
func (r *Runner) runBegins() {
	select {
	case r.begins <- struct{}{}:
	default: // it is about to look anyway
	}
}

// work goes on until ctx ends. Then it stops the agent, and tells the server.
func (w *worker) work(ctx context.Context) error {
	if err := w.load(); err != nil {
		return err
	}
	if _, _, err := w.spent.until(); err != nil {
		return err // without knowing what today has cost, nothing starts
	}
	w.over = make(chan tool.End, 1)
	w.chat.free() // files of an answer that was cut off go now, also without a server
	for ctx.Err() == nil {
		if err := w.look(ctx); err != nil && ctx.Err() == nil && !isLost(err) {
			w.say("The server refused something about a run: %s.\n", strings.TrimSuffix(visible.Text(err.Error()), "."))
		} else if err == nil && w.now == nil && w.memory.Run == "" && !w.chat.working() {
			w.tidy(ctx)
		}
		if since(w.heard) >= w.alone {
			w.chat.end(errRunnerStops)
			if w.now != nil {
				w.now.Stop()
			}
		}
		select {
		case <-ctx.Done():
		case <-w.wake:
		case <-w.chosen: // so that the page names the new ones in its question
		case <-w.pause():
		case end := <-w.over:
			w.ended(end)
		case result := <-w.chat.done():
			w.chat.ended(result)
		}
	}
	w.chat.last()
	if w.now != nil {
		w.now.Stop()
		w.ended(<-w.over)
	}
	last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	w.chat.tell(last)
	// If this fails, the next start says that the run was interrupted. The changes go now, because the next start
	// doesn't know the agent's secrets any more, and then it can't send them.
	if w.tell(last) == nil && w.now == nil {
		w.send(last)
	}
	return nil
}

func isLost(err error) bool { var no refusal; return !errors.As(err, &no) }

// since also counts the time while the computer sleeps, when the usual clock stands still.
func since(then time.Time) time.Duration {
	return max(time.Since(then), time.Now().Round(0).Sub(then.Round(0)))
}

// load reads the memory. A run in there has perhaps started before a crash, so it's over.
func (w *worker) load() error {
	text, err := os.ReadFile(w.path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && json.Unmarshal(text, &w.memory) != nil {
		return fmt.Errorf("the file %s is damaged", w.path())
	}
	if !w.memory.Counts {
		if err := w.spent.create(); err != nil {
			return err
		}
		w.memory.Counts = true
	}
	w.memory.Start++
	return w.save()
}

func (w *worker) path() string { return filepath.Join(w.folder, "work.json") }

func (w *worker) save() error {
	text, err := json.Marshal(w.memory)
	if err != nil {
		return err
	}
	return replaceFile(w.path(), text)
}

// look asks the server what there is to do, and does it.
func (w *worker) look(ctx context.Context) error {
	w.checkFolder()
	w.chat.check()
	if w.memory.Run != "" && w.now == nil && w.result == nil && w.memory.Pause == nil {
		if err := w.clean(w.home(w.memory.name())); err != nil {
			return err // something of it still runs, so it isn't over
		}
		w.result = &api.RunResult{State: api.RunResultStateInterrupted, Reason: "runner-stopped", Work: w.keep(w.memory.name())}
	}
	if err := errors.Join(w.chat.tell(ctx), w.tell(ctx)); err != nil {
		return err
	}
	if w.now == nil {
		w.send(ctx)
	}
	if w.memory.Claim == "" {
		w.memory.Claim = newUUID()
		if err := w.save(); err != nil {
			return err
		}
	}
	report := api.RunnerReport{Question: w.question(), Runs: []string{}, Claims: []string{w.memory.Claim}, Answers: w.chat.ids()}
	if now, err := w.spent.limits(); err == nil {
		report.Limits = &api.RunnerLimits{Minutes: now.Minutes, Cost: now.Cost}
	}
	if w.now != nil {
		report.Runs, report.Claims = []string{w.memory.Run}, []string{}
	} else {
		now, until, err := w.spent.until()
		if err != nil && !w.paused {
			w.say("Agents can't work on this computer now: %s.\n", err)
		} else if until != nil && !w.paused {
			w.say("What's left of this computer's daily limit of US$%d can't cover another run of up to US$%d. Wait until %s or check your limits with %s rules.\n", now.Day, now.Cost, until.Format("2 January, 15:04"), ProgramName())
		}
		report.PausedUntil = until
		w.paused = until != nil || err != nil
	}
	var todo api.RunnerWork
	asked := time.Now()
	if err := w.server.ask(ctx, "POST", "/api/v1/runner/work", report, http.StatusOK, &todo); err != nil {
		return err
	}
	w.heard = asked
	if w.chat.working() {
		if slices.Contains(todo.Stop, w.chat.id) {
			w.chat.end(errStoppedByServer)
		}
		return nil // one agent at a time
	}
	if w.now != nil {
		for _, id := range todo.Stop {
			if id == w.memory.Run {
				w.now.Stop()
			}
		}
		if todo.Messages != nil {
			mine := slices.DeleteFunc(*todo.Messages, func(one api.RunMessageForAgent) bool { return one.RunId != w.memory.Run })
			return w.log.pass(w.now, mine)
		}
		return nil
	}
	if !w.chat.free() {
		return nil
	}
	taken, err := w.chat.take(ctx) // before the runs, because somebody waits for it in a channel
	if taken || w.paused {
		return err
	}
	return errors.Join(err, w.take(ctx)) // a problem with questions doesn't hold up the runs
}

// checkFolder stops the agent if its project's folder isn't approved any more, or was moved. It asks nobody
// else, so it also works without a connection. If the list can't be read, that is a no.
func (w *worker) checkFolder() {
	if w.now == nil || w.taken {
		return
	}
	if projects, err := w.projects(); err != nil || !slices.Contains(projects, w.of) {
		w.say("The approved folder was taken back or moved, so the agent is stopped.\n")
		w.taken = true
		w.now.Stop()
	}
}

func (w *worker) question() api.QuestionNumber {
	w.count++
	return api.QuestionNumber{Start: w.memory.Start, Count: w.count}
}

// A run's ID becomes the name of a folder, so the server can't send anything else.
var uuidText = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// take asks for the next run and starts it.
func (w *worker) take(ctx context.Context) error {
	askFor := w.forClaim
	if askFor == nil {
		askFor = w.projects
	}
	projects, err := askFor()
	if err != nil {
		return err
	}
	ask := api.RunnerClaim{Question: w.question(), Claim: w.memory.Claim, Projects: append([]string{}, projects...), Places: 1, GoesOn: new(true)}
	if w.tools != nil {
		tools := w.tools()
		if len(tools) == 0 {
			return nil // the run waits, and the page says why. An empty list would mean Claude Code
		}
		ask.Tools = &tools
	}
	var taken api.ClaimedRun
	err = w.server.ask(ctx, "POST", "/api/v1/runner/claims", ask, http.StatusOK, &taken)
	if refusedWith(err, api.NotFound) {
		w.memory.Claim = "" // from before this computer was connected again. The next look makes another
		return w.save()
	}
	if err != nil || taken.Run == nil {
		return err
	}
	run := taken.Run
	if !uuidText.MatchString(run.Id) || run.Stretch != nil && (run.Stretch.Number < 1 || run.Stretch.Number > 1 && (run.Continues == nil || run.Stretch.Question == nil && !w.requests.goesOn(run.Id))) {
		return errNotWorkbench
	}
	if run.Open {
		err := w.server.ask(ctx, "POST", "/api/v1/runner/runs/"+run.Id+"/confirm", nil, http.StatusNoContent, nil)
		if err != nil && !refusedWith(err, api.RunOver) {
			return err // nothing has started, so the same claim finds it again
		}
		run.Open = err == nil
	}
	// From here on, a crash means that it has perhaps started.
	w.memory.Run, w.memory.Claim, w.memory.Stretch, w.memory.Tokens = run.Id, "", 0, run.Tokens != nil && *run.Tokens
	if run.Stretch != nil {
		w.memory.Stretch = run.Stretch.Number
	}
	if err := w.save(); err != nil {
		return err
	}
	if !run.Open {
		w.result = &api.RunResult{State: api.RunResultStateStopped, Reason: "person", CostKnown: true, Tokens: &api.RunTokens{}}
		return w.tell(ctx)
	}
	name := visible.Text(run.Ticket)
	if !(run.Cost >= leastCost) && w.memory.Stretch < 2 { // Claude Code gets the limit in whole cents, and 0 could mean none
		w.result = &api.RunResult{State: api.RunResultStateFailed, Reason: "no-start", Detail: "a run needs a cost limit", CostKnown: true, Tokens: &api.RunTokens{}}
		return w.tell(ctx)
	}
	most, err := w.spent.limits()
	fits := false
	if err == nil {
		fits, err = w.spent.reserve(localName(*run), float64(most.Cost))
	}
	if errors.Is(err, errCounted) {
		w.say("The server handed out a run for %s again that has started here before. It doesn't start twice.\n", name)
		w.result = &api.RunResult{State: api.RunResultStateFailed, Reason: "started-before"}
		return w.tell(ctx)
	}
	if err != nil || !fits {
		w.result = &api.RunResult{State: api.RunResultStateFailed, Reason: "day-limit", CostKnown: true, Tokens: &api.RunTokens{}}
		return errors.Join(err, w.tell(ctx))
	}
	// Exactly what was counted just now, also if the owner chooses others in this moment.
	run.Minutes, run.Cost = min(most.Minutes, run.Minutes), min(float64(most.Cost), run.Cost)
	if w.memory.Stretch > 1 {
		over, err := w.takeOff(run, most)
		if err != nil {
			w.settle(0)
			w.result = &api.RunResult{State: api.RunResultStateFailed, Reason: "no-start", CostKnown: true, Tokens: &api.RunTokens{}}
			return errors.Join(err, w.tell(ctx))
		}
		if over != "" {
			w.say("Nothing is left of a limit for the run on %s, so its agent doesn't go on.\n", name)
			w.settle(0)
			w.result = &api.RunResult{State: api.RunResultStateStopped, Reason: string(over), CostKnown: true, Tokens: &api.RunTokens{}}
			return w.tell(ctx)
		}
	}
	w.log = &journal{path: "/api/v1/runner/runs/" + run.Id + "/log"}
	if run.Stretch != nil {
		w.log.last = run.Stretch.Lines
	}
	started, err := w.begin(ctx, w.home(localName(*run)), *run, w.log)
	if err != nil {
		w.say("The agent couldn't start on %s: %s.\n", name, err)
		w.settle(0)
		w.result = &api.RunResult{State: api.RunResultStateFailed, Reason: "no-start", Detail: line(err.Error()), CostKnown: true, Tokens: &api.RunTokens{}}
		var missing noFolder
		if errors.As(err, &missing) {
			w.result.Reason, w.result.Detail = "no-folder", "" // why can name a path, and the server never learns one
			if errors.Is(missing.error, errMissingGit) {
				w.result.Reason, w.result.Detail = "no-start", "It didn't start, because the approved folder isn't a Git project any more. The computer's owner can approve the top folder of one. Then retry."
			}
		}
		if errors.As(err, new(noCopy)) {
			w.result.Reason, w.result.Detail = "no-copy", ""
		}
		return w.tell(ctx)
	}
	w.say("Preparing to start an agent on %s.\n", name)
	if _, preparingCopy := started.(*preparing); !preparingCopy {
		w.busy(name)
	}
	w.now, w.of, w.with, w.taken = started, run.ProjectId, codingOf(*run), false
	go func(log *journal) { w.over <- log.follow(ctx, w.server, started) }(w.log)
	if run.Messages != nil { // sent while the run waited for the answer
		return w.log.pass(started, *run.Messages)
	}
	return nil
}

const leastCost = 0.01 // in US$, that a coding tool can start with

// takeOff leaves only what the earlier stretches of a run haven't used, also of a limit that the owner has lowered
// since then. If nothing is left, it says which limit that is.
func (w *worker) takeOff(run *api.RunForRunner, most limits) (over tool.Reason, err error) {
	cost, err := w.spent.before(run.Id, run.Stretch.Number)
	if err != nil {
		return "", err
	}
	run.Cost = min(run.Cost, float64(most.Cost)-cost)
	if !(run.Cost >= leastCost) {
		return tool.CostLimit, nil
	}
	if run.Stretch.Seconds == nil || run.Stretch.UsedSeconds == nil {
		return "", nil // a server from before says only whole minutes
	}
	left := min(*run.Stretch.Seconds, most.Minutes*60-max(0, *run.Stretch.UsedSeconds))
	if left < 1 {
		return tool.TimeLimit, nil
	}
	run.Stretch.Seconds = &left
	return "", nil
}

// timeOf is how long the agent may work in this stretch.
func timeOf(run api.RunForRunner) time.Duration {
	if run.Stretch != nil && run.Stretch.Number > 1 && run.Stretch.Seconds != nil && run.Stretch.UsedSeconds != nil {
		return time.Duration(*run.Stretch.Seconds) * time.Second
	}
	return time.Duration(run.Minutes) * time.Minute
}

// ended remembers how the run ended, until the server has heard it.
func (w *worker) ended(end tool.End) {
	w.now = nil
	switch {
	case end.Asked == nil:
		w.say("The agent has ended: %s.\n", end.State)
	case end.Asked.Command != "":
		w.say("The agent asks for a command that the rules don't permit: %s\n", visible.Text(end.Asked.Command))
	case end.Asked.Call > 0:
		w.say("The agent wants to use a connected tool, and needs a yes on the page.\n")
	default:
		w.say("The agent has a question. It goes on when someone has answered.\n")
	}
	w.result = &api.RunResult{
		State: api.RunResultState(end.State), Reason: string(end.Reason), Detail: line(end.Detail),
		Version: end.Version, Model: end.Model, Cost: end.Cost, CostKnown: end.Known(),
	}
	if used := end.Tokens; used != nil {
		w.result.Tokens = &api.RunTokens{Input: used.Input, Cached: used.Cached, Output: used.Output}
	}
	if end.Known() {
		w.settle(end.Cost)
	}
	if w.taken && end.State == tool.Stopped {
		w.result.Reason = "folder-removed"
	}
	if len(end.Left) > 0 {
		w.say("Workngn couldn't end every program of the agent.\n") // so keep gets no proof, and saves nothing
	}
	w.result.Work, w.result.Summary = w.keep(w.memory.name()), summary(end)
	switch {
	case end.Asked != nil: // the server knows whether anything is left for an answer
		// Only with Claude Code can a yes be for one command. The others would run it anyway, or never.
		question, goesOn, err := w.requests.ask(w.memory.Run, *end.Asked, w.with == api.ToolClaude && w.approves(w.of))
		if err != nil {
			w.say("Couldn't write down what the agent asked: %s.\n", visible.Text(err.Error()))
		}
		if question != nil || goesOn {
			w.rest(question, goesOn)
		}
	case end.State == tool.Finished && w.requests.wasOnce(w.memory.Run, w.memory.Stretch):
		w.result.Summary = nil // what the agent said before is about its work, and this only about the command
		w.rest(nil, true)
	case w.memory.Stretch > 1 && end.State == tool.Failed && slices.Contains(triesAgain, w.result.Reason):
		w.rest(nil, false)
	}
	w.busy() // only now, because the app may quit after it
}

// triesAgain are the reasons why an agent couldn't go on after an answer, but can when a person has done
// something. The answer isn't lost: the server hands the run out again after a few minutes.
var triesAgain = []string{"copy-changed", "not-saved", "no-copy", "no-skills", "no-secrets"}

// rest turns the result into one after which the run can go on: with an answer, at once, or if both are
// missing, when a person has done something here.
func (w *worker) rest(question *api.NewRunQuestion, goesOn bool) {
	w.memory.Pause = &api.RunPause{Question: question, Result: *w.result}
	if goesOn {
		w.memory.Pause.GoesOn = &goesOn
	}
	w.result = nil
	if err := w.save(); err != nil {
		w.say("Couldn't note that the run can go on later: %s.\n", err) // it only matters after a crash
	}
}

const mostSaid = 8000 // characters of the agent's last message. The server keeps no more either

// summary is what people read about the run first: the agent's own words, and what we saw it do. If it
// never worked, there is nothing to say.
func summary(end tool.End) *api.RunSummary {
	if end.Message == "" && end.Did.Ran == 0 {
		return nil
	}
	said := []rune(strings.ToValidUTF8(end.Message, ""))
	all := &api.RunSummary{Said: string(said[:min(len(said), mostSaid)]), Cut: len(said) > mostSaid, Ran: end.Did.Ran, ChangedAfter: end.Did.ChangedAfter, Commands: []api.RunCommand{}}
	for _, one := range end.Did.Commands {
		all.Commands = append(all.Commands, api.RunCommand{Text: one.Text, Failed: one.Failed})
	}
	return all
}

// settle counts what the run really cost. If that fails, its whole limit stays counted.
func (w *worker) settle(cost float64) {
	if err := w.spent.settle(w.memory.name(), cost); err != nil {
		w.say("Couldn't save what the agent cost, so its whole limit counts: %s.\n", err)
	}
}

// tell sends the result of the last run. After a clear no, there is nobody to tell it to.
func (w *worker) tell(ctx context.Context) error {
	if w.result == nil && w.memory.Pause == nil {
		return nil
	}
	if w.log != nil {
		if err := w.log.send(ctx, w.server); err != nil {
			return err
		}
	}
	stretch := func(result *api.RunResult) {
		if w.memory.Stretch > 0 {
			result.Stretch = &w.memory.Stretch
		}
		if !w.memory.Tokens {
			result.Tokens = nil
		}
	}
	path := "/api/v1/runner/runs/" + w.memory.Run
	var err error
	if pause := w.memory.Pause; pause != nil {
		stretch(&pause.Result)
		err = w.server.ask(ctx, "POST", path+"/pause", pause, http.StatusNoContent, nil)
	} else {
		stretch(w.result)
		err = w.server.ask(ctx, "POST", path+"/end", w.result, http.StatusNoContent, nil)
		if err == nil {
			w.requests.forget(w.memory.Run)
		}
	}
	if err != nil && !refusedWith(err, api.NotFound) && !refusedWith(err, api.InvalidRequest) {
		return err
	}
	w.result, w.log = nil, nil
	w.memory.Run, w.memory.Stretch, w.memory.Pause, w.memory.Tokens = "", 0, nil, false
	return errors.Join(err, w.save())
}

func (w *worker) home(run string) string { return filepath.Join(w.folder, "runs", run) }

// closedFor adds what belongs to Workngn itself. The folders of those on this computer are on the list in keyplaces
// too: this is a second lock, in case something is wrong with the first.
func (r *Runner) closedFor(folders []string) []string {
	all := append(slices.Clone(folders), r.store.folder)
	for _, place := range keyplaces.Locals(r.home) {
		all = append(all, place.Folder)
	}
	return all
}

func cleanUp(home string) error {
	records, err := filepath.Glob(filepath.Join(home, "own", programRecord+"*"))
	if err != nil {
		return err
	}
	var left []process.Process
	for _, record := range append(records, tool.RecordPath(filepath.Join(home, "own"))) {
		still, problem := process.CleanUp(record)
		left, err = append(left, still...), errors.Join(err, problem)
	}
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("%d programs of an earlier run still work", len(left))
	}
	return nil
}

// noFolder says why the approved folder can't be used.
type noFolder struct{ error }

// beginner starts the coding tool in a copy of the project, but only if the project's folder is approved and still the
// same. pretend is the program that plays it, unless this runner starts the real one. It returns before the copy is
// there, see preparing.
func (r *Runner) beginner(pretend string, from server, desk desk) func(ctx context.Context, home string, run api.RunForRunner, log *journal) (agent, error) {
	return r.beginWith(pretend, from, desk, tool.Start)
}

func (r *Runner) beginWith(pretend string, from server, desk desk, start func(tool.Tool, tool.Job) (tool.Run, error)) func(ctx context.Context, home string, run api.RunForRunner, log *journal) (agent, error) {
	return func(ctx context.Context, home string, run api.RunForRunner, _ *journal) (agent, error) {
		project, err := r.Folder(run.ProjectId)
		if err != nil {
			return nil, noFolder{err}
		}
		chosen, err := r.rulesFor(run.ProjectId)
		if err != nil {
			return nil, noFolder{err}
		}
		if chosen == nil {
			chosen = &rules{} // no command, and nothing else to read
		}
		coding, err := r.codingFor(run, *chosen)
		if err != nil {
			return nil, err
		}
		key, err := r.keyFor(ctx, coding)
		if err != nil {
			return nil, err
		}
		program, err := r.programFor(ctx, coding, pretend)
		if err != nil {
			return nil, err
		}
		begin := func(ctx context.Context, tell func(tool.Event)) (agent, error) {
			self, err := os.Executable()
			if err != nil {
				return nil, err
			}
			if err := os.MkdirAll(filepath.Join(home, "own"), 0o700); err != nil { // before the copy, see desk.keep
				return nil, err
			}
			if home, err = filepath.EvalSymlinks(home); err != nil {
				return nil, err
			}
			prepare := desk.prepare
			if run.Continues != nil {
				prepare = desk.goOn
			} else {
				tell(tool.Event{Kind: tool.Note, Text: "Making a copy of the project."})
			}
			copy, err := prepare(ctx, project, run, *chosen, tell)
			if err != nil {
				return nil, err
			}
			asked := requests{filepath.Join(r.store.folder, "requests")}
			may, err := asked.rule(run, chosen.Approve && coding.Can().OneCommand)
			if err != nil {
				desk.leave(copy, run)
				return nil, err
			}
			var skills string
			var given, own []skill
			if may.Once == "" && !coding.Can().Skills && run.Text.Skills != nil && len(*run.Text.Skills) > 0 {
				tell(tool.Event{Kind: tool.Note, Text: coding.Name().Title() + " can't use the skills from the agent's owner yet, so the agent works without them."})
				run.Text.Skills = nil // also takes away what an earlier run got
			}
			if may.Once == "" { // for a single command, it needs none
				if skills, given, err = desk.giveSkills(ctx, from, copy, run, tell); err != nil {
					desk.leave(copy, run)
					return nil, err
				}
				more := 0
				if own, more = ownSkills(copy.Folder); len(own) > 0 {
					tell(tool.Event{Kind: tool.Note, Text: ownNote(own, more)})
				}
			}
			// From here on, everything that is said, written or sent must be without their values. No tool can use
			// a secret yet, so for now only the hider gets them.
			if _, err = giveSecrets(ctx, from, run, desk.notes, tell); err != nil {
				desk.leave(copy, run)
				return nil, err
			}
			known := append(r.usedKeys.list(), from.key.reveal())
			earlier := copy.Session
			number, remembers := memoryFor(coding, earlier)
			if run.Continues != nil && !remembers {
				tell(tool.Event{Kind: tool.Note, Text: "The agent's memory of the earlier run is gone. It starts with a new one, and gets the earlier summary."})
			}
			word := ""
			if run.Stretch != nil && run.Stretch.MayAsk {
				word = "question-" + strings.ToLower(rand.Text()[:12])
			}
			commands := append(slices.Clone(chosen.Commands), may.Allowed...)
			if may.Once != "" {
				commands, word = nil, "" // nothing else, and it goes on right after
			}
			hider := tool.NewHider(r.home, known...)
			desk.addProjectFile(ctx, copy, &run, coding.ProjectFiles(), hider, tell)
			var others *workspace.Connected
			mine := &localPrograms{runner: r, run: run, from: from, calls: asked, tell: tell, hide: hider, place: func() localtools.Place {
				return localtools.Place{Helper: []string{self, HelperCommand}, Run: localName(run) + "-" + rand.Text()[:8], Record: filepath.Join(home, "own", programRecord+rand.Text()[:8]+".json"),
					Longest: timeOf(run) + 5*time.Minute} // we end it earlier, with the agent
			}}
			working := false
			defer func() {
				if !working {
					mine.close()
				}
			}()
			if usesTools(run, may) && !coding.Can().Workspace {
				tell(tool.Event{Kind: tool.Note, Text: coding.Name().Title() + " can't use connected tools yet, so the agent works without them."})
				run.Text.Tools = nil
			} else if usesTools(run, may) {
				if others, err = openTools(ctx, from, run, hider, mine, tell); err != nil {
					desk.leave(copy, run)
					return nil, err
				}
			}
			if hearsDecision(run) { // after the tools are open, because then the server knows if the action has changed
				if may.Called, err = makeAllowed(ctx, from, run, hider, mine); err != nil {
					desk.leave(copy, run)
					return nil, err
				}
			}
			if !coding.Can().Workspace {
				run.Workspace = nil // otherwise its rules would name tools that it hasn't got
			}
			instructions, task, err := forAgent(run, remembers, word, may, given, own)
			if err == nil {
				err = ctx.Err() // stopped just now
			}
			if err == nil { // disconnected just now, because all of this can take minutes
				err = r.mayUse(codingOf(run))
			}
			if err == nil { // before the start, so that a crash can't hide that the session went on
				err = desk.copies.Remember(ctx, copy.Name, copies.Session{ID: number, Spent: -1, Tool: string(coding.Name())})
			}
			if err == nil {
				err = asked.use(run, may)
			}
			if err != nil {
				desk.leave(copy, run)
				return nil, err
			}
			closed := r.closedFor(copy.Closed)
			var ours *tool.Server
			done := func() {}
			var ask workspace.Ask
			if usesWorkspace(run, may) {
				ask = from.lookUp(run)
			}
			if ask != nil || others.Any() {
				tools, err := workspace.Open(ask, others, hider.Clean, func(err error) {
					r.say("The agent can't reach its tools for the workspace at the moment: %s. The runner tries again.\n", visible.Text(err.Error()))
				})
				if err != nil {
					tell(tool.Event{Kind: tool.Note, Text: "The tools for the workspace and the connected ones didn't start. The agent works without them."})
				} else {
					ours, done = tools.Server(self), tools.Close
					closed = append(closed, tools.Folder())
				}
			}
			started, err := start(coding, tool.Job{
				Program: program, Helper: []string{self, HelperCommand}, Run: localName(run),
				Session: number, GoesOn: remembers, SessionOf: coding.Name(), Spent: earlier.Spent, Used: earlier.Used, APIKey: key,
				Folder: filepath.Join(home, "own"), Copy: copy.Folder, Temp: copy.Temp, Skills: skills,
				Commands: commands, Once: may.Once, Read: chosen.Read, Websites: chosen.Websites,
				Model: run.Model, Level: string(run.Level),
				Instructions: instructions, Task: task, Word: word, Time: timeOf(run), Budget: run.Cost, Secrets: known,
				Closed:    closed, // also our settings, because whoever writes there could approve folders
				Workspace: ours,
			})
			if err != nil {
				done()
				desk.leave(copy, run)
				return nil, err
			}
			working = true
			return remembering{waiting{started, others}, func(end tool.End) { // Codex and OpenCode choose the number of the session themselves
				mine.close() // first, because a call can hold up the rest
				done()
				if err := desk.copies.Remember(context.WithoutCancel(ctx), copy.Name, copies.Session{ID: end.Session, Spent: end.Spent, Used: end.Used, Tool: string(coding.Name())}); err != nil {
					r.say("Couldn't note what the agent's memory has cost, so it counts again next time: %s.\n", visible.Text(err.Error()))
				}
			}}, nil
		}
		// Report preparation before the goroutine can report that the agent started.
		name := visible.Text(run.Ticket)
		r.tell("work", fields{"tickets": []string{name}, "preparing": true})
		return startPreparing(ctx, func(ctx context.Context, tell func(tool.Event)) (agent, error) {
			started, err := begin(ctx, tell)
			if err == nil {
				r.tellWork(name)
			} else if ctx.Err() == nil {
				r.say("The agent couldn't start on %s: %s.\n", visible.Text(run.Ticket), visible.Text(err.Error()))
			}
			return started, err
		}), nil
	}
}

// line makes one short line that the server accepts.
func line(text string) string {
	runes := []rune(visible.Text(strings.ToValidUTF8(text, "")))
	return visible.Text(string(runes[:min(len(runes), 400)]))
}

func newUUID() string {
	id := make([]byte, 16)
	rand.Read(id) // never fails
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

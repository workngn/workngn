package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
	"workbench/internal/visible"
)

// An agent can ask for one command that the rules don't permit, if the computer's owner has switched that
// on. It ends, the owner decides on the page, and then it goes on.
//
// The page can only say yes or no to what is written down here, before anyone is asked. So neither the
// server nor a text on the ticket can bring in another command. A yes counts for one start, and that is
// written down before the start, so a crash can't make it count twice.

const (
	yesHolds     = 24 * time.Hour // by this computer's clock, since the agent asked
	mostUnfit    = 3              // requests in a row that nobody was asked about. After that, the run just ends
	oldRequests  = 30 * 24 * time.Hour
	hiddenInText = "[hidden]"
)

// request is the newest one of a run.
type request struct {
	Command string    `json:"command"`
	At      time.Time `json:"at"`
	Unfit   string    `json:"unfit,omitempty"` // why nobody was asked
	Used    int       `json:"used,omitempty"`  // the stretch that a yes was for
	Once    bool      `json:"once,omitempty"`  // that yes was for a single time
}

// wishes are what an agent asked for in one run, and what it may do until the run ends.
type wishes struct {
	Request *request `json:"request,omitempty"`
	Allowed []string `json:"allowed,omitempty"`
	Unfit   int      `json:"unfit,omitempty"`
	// Call is one of a program on this computer that a person has to allow.
	Call *askedCall `json:"call,omitempty"`
}

// askedCall is a call exactly as the agent wanted it. After the yes, only this is made, and only once.
type askedCall struct {
	Number  int       `json:"number"`
	Program string    `json:"program"`
	Action  string    `json:"action"`
	Fields  string    `json:"fields"`
	Print   string    `json:"print"` // of the action, as it was then
	At      time.Time `json:"at"`
	Used    bool      `json:"used,omitempty"` // written down before the call
}

// requests keeps them in our own folder, which agents can't open. Each run has a file.
type requests struct{ folder string }

func (r requests) path(run string) string { return filepath.Join(r.folder, run+".json") }

func (r requests) load(run string) (w wishes, err error) {
	if !uuidText.MatchString(run) {
		return w, errNotWorkbench
	}
	text, err := os.ReadFile(r.path(run))
	if errors.Is(err, fs.ErrNotExist) {
		return w, nil
	}
	if err == nil && json.Unmarshal(text, &w) != nil {
		err = fmt.Errorf("the file %s is damaged", r.path(run))
	}
	if err != nil {
		return wishes{}, err
	}
	return w, nil
}

func (r requests) save(run string, w wishes) error {
	text, err := json.Marshal(w)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(r.folder, 0o700); err != nil {
		return err
	}
	return replaceFile(r.path(run), text)
}

// forget is for a run that is over.
func (r requests) forget(run string) {
	if uuidText.MatchString(run) {
		os.Remove(r.path(run)) // if it stays, tidy takes it later. No other run ever reads it
	}
}

// tidy removes the files of runs that ended while this computer was away.
func (r requests) tidy() {
	files, _ := os.ReadDir(r.folder) // without the folder, there are none
	for _, file := range files {
		info, err := file.Info()
		if run, ok := strings.CutSuffix(file.Name(), ".json"); ok && err == nil && time.Since(info.ModTime()) > oldRequests {
			r.forget(run)
		}
	}
}

// ask writes down what an agent asked, and returns what to send to the server. Without a question, the run
// goes on by itself if goesOn is true, because the agent must hear why nobody was asked. Otherwise it's over.
func (r requests) ask(run string, asked tool.Question, may bool) (question *api.NewRunQuestion, goesOn bool, err error) {
	now, err := r.load(run)
	if err != nil {
		now = wishes{} // nothing of it counts any more
	}
	if asked.Command == "" {
		question = &api.NewRunQuestion{Text: asked.Text, Choices: append([]string{}, asked.Choices...)}
		if asked.Call > 0 { // it's stored already: by the server, and for a program also here
			kind := api.NewRunQuestionKindAction
			question = &api.NewRunQuestion{Kind: &kind, Reason: &asked.Text, Call: &asked.Call, Choices: []string{}}
		}
		if now.Request == nil && err == nil {
			return question, false, nil
		}
		now.Request = nil // so a later yes can't be for the old one
		return question, false, r.save(run, now)
	}
	now.Request = &request{Command: asked.Command, At: time.Now()}
	if unfit := fits(asked.Command, may); unfit != nil {
		now.Unfit++
		now.Request.Unfit = visible.Text(unfit.Error())
		if now.Unfit > mostUnfit {
			return nil, false, nil
		}
		if err := r.save(run, now); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
	now.Unfit = 0
	if err := r.save(run, now); err != nil {
		return nil, false, err
	}
	kind := api.NewRunQuestionKindCommand
	return &api.NewRunQuestion{Kind: &kind, Text: asked.Command, Reason: &asked.Text, Choices: []string{}}, false, nil
}

// fits says why the owner can't be asked about a command. What people see must be all that would run.
func fits(command string, may bool) error {
	if !may {
		return errors.New("on this computer, nobody can allow a command for this project")
	}
	if strings.Contains(command, "*") {
		return errors.New("the command has a *, so it would stand for many")
	}
	if strings.Contains(command, hiddenInText) {
		return errors.New("the command has something in it that looks like a key")
	}
	return goodCommand(command)
}

// ruling is what a start of an agent may do besides the rules, and what the agent hears about its request.
type ruling struct {
	MayAsk  bool     // for commands
	Once    string   // the only command of this start
	Allowed []string // until the run ends
	Note    string   // empty if it asked for no command
	Command string
	Why     string        // nobody was asked
	Called  *toolDecision // if it asked for a call of a connected tool instead
}

const goOnWithout = " Don't look for another way to do the same. Go on without it if you can, and say in your last message what is missing.\n\n"

// rule decides what the answer from the server is worth here.
func (r requests) rule(run api.RunForRunner, may bool) (ruling, error) {
	all := ruling{MayAsk: may}
	if run.Stretch == nil || run.Stretch.Number < 2 {
		return all, nil
	}
	now, err := r.load(run.Id)
	if err != nil {
		return ruling{}, err
	}
	if may {
		all.Allowed = now.Allowed
	}
	question := run.Stretch.Question
	about := question != nil && question.Kind == api.RunQuestionKindCommand
	asked := now.Request
	if asked == nil {
		if about { // we never asked for this
			all.Command, all.Note = question.Text, "You can't run the command below."+goOnWithout
		}
		return all, nil
	}
	all.Command = asked.Command
	var decision api.RunAnswerDecision
	if about && question.Text == asked.Command && question.Answer != nil && question.Answer.Decision != nil {
		decision = *question.Answer.Decision
	}
	age := time.Since(asked.At)
	switch {
	case asked.Unfit != "":
		all.Why = asked.Unfit
		all.Note = "You asked for a command, but nobody was asked about it. Below is why. A longer command can be a script in the project, which people can read." + goOnWithout
	case asked.Used > 0 && asked.Once:
		all.Note = "The command below was allowed for one time, and that time is over. You can't run it again. Look at the files to see what it did, and go on with your work.\n\n"
	case asked.Used > 0 && may:
		all.Note = "You may run the command below until this run ends, exactly as it's written there. Go on with your work.\n\n"
	case decision == api.RunAnswerDecisionRefused && question.Answer.Author == "":
		all.Note = "You asked for a command, and nobody decided in time. So it's refused." + goOnWithout
	case decision == api.RunAnswerDecisionRefused:
		all.Note = "You asked for a command, and the owner of this computer refused it." + goOnWithout
	case !may || age < 0 || age > yesHolds || decision != api.RunAnswerDecisionOnce && decision != api.RunAnswerDecisionRun:
		all.Note = "You asked for a command, but there is no yes that counts. So it's refused." + goOnWithout
	case decision == api.RunAnswerDecisionOnce:
		all.Once = asked.Command
		all.Note = "You asked for a command, and the owner of this computer allows it once. This step is only for that. Run exactly the command below, one time, also if it fails. Add nothing to it, such as a pipe or a redirect, because anything else ends this run. " +
			"Meanwhile you can read files, but not change them, and you can run nothing else. When the command has ended, say in one sentence how it went, and end there. After that, you go on with your work.\n\n"
	default:
		all.Allowed = append(slices.Clone(all.Allowed), asked.Command)
		all.Note = "You asked for a command, and the owner of this computer allows it until this run ends, exactly as it's written below. Go on with your work.\n\n"
	}
	return all, nil
}

// use writes down that a yes counts for this start, right before it. If that fails, nothing may start.
func (r requests) use(run api.RunForRunner, with ruling) error {
	if run.Stretch == nil || run.Stretch.Number < 2 || with.Command == "" {
		return nil
	}
	now, err := r.load(run.Id)
	if err != nil || now.Request == nil || now.Request.Used > 0 {
		return err
	}
	if with.Once == "" && slices.Equal(with.Allowed, now.Allowed) || with.Once == "" && !with.MayAsk {
		return nil // no yes
	}
	now.Request.Used, now.Request.Once = run.Stretch.Number, with.Once != ""
	if with.Once == "" {
		now.Allowed = with.Allowed
	}
	return r.save(run.Id, now)
}

// wasOnce says if this stretch was only for one command. Then the run goes on after it.
func (r requests) wasOnce(run string, stretch int) bool {
	now, err := r.load(run)
	return err == nil && now.Request != nil && now.Request.Once && now.Request.Used == stretch
}

// goesOn says if a run can go on although the server has no question for it.
func (r requests) goesOn(run string) bool {
	now, err := r.load(run)
	return err == nil && now.Request != nil && (now.Request.Unfit != "" || now.Request.Used > 0)
}

// Package tool is what the runner knows about every coding tool, whichever it is: Claude Code, Codex or
// OpenCode. Each tool has a package of its own that starts it, reads what it writes, and ends it. All of
// them must pass the same tests, see tooltest.
//
// The runner decides everything in a Job: folders, permitted commands and limits. The texts come from
// other people, and nothing in them can change a setting.
package tool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"workbench/internal/runner/process"
)

// Name is how we store a tool.
type Name string

const (
	Claude   Name = "claude"
	Codex    Name = "codex"
	OpenCode Name = "opencode"
	Kimi     Name = "kimi"
)

// Title is the name that people know.
func (n Name) Title() string {
	switch n {
	case Claude:
		return "Claude Code"
	case Codex:
		return "Codex"
	case OpenCode:
		return "OpenCode"
	case Kimi:
		return "Kimi"
	}
	return "The coding tool"
}

// UnknownEvent leaves the payload out of the log. Even the event name comes from the program.
func (n Name) UnknownEvent() Event {
	return Event{Kind: Note, Text: n.Title() + " sent something new that Workngn doesn't know. It isn't shown here."}
}

func (n Name) MissingModel(model string) string {
	return n.Title() + " couldn't use " + Short(model) + ". Whoever starts the run can choose another model on the ticket."
}

// Tool is one coding tool. Each can start, show what it does, stop, and go on with a session. A program
// that can't do one of these isn't offered at all. Only what is in Can may be missing.
type Tool interface {
	Name() Name
	Can() Can
	// ProjectFiles names the files with a project's own rules that people write for this tool, the best one
	// first. The tool must not load them itself. The runner adds one to the task, where everyone can see it.
	ProjectFiles() []string
	// Look finds out if the tool can work here. It costs nothing, and no AI service is asked.
	Look(context.Context) Found
	// Remembers says if the tool still has a session on this computer.
	Remembers(session string) bool
	// Start is called by the function Start, which checks the job first.
	Start(Job) (Run, error)
}

// Can is what a tool supports. It's always the same for a version of the runner. The server gets it too,
// so that the page can hide what doesn't work.
type Can struct {
	Messages    bool `json:"messages"`    // it takes a text while it works
	CommandList bool `json:"commandList"` // it runs only the commands of the job. Otherwise, the list is advice
	OneCommand  bool `json:"oneCommand"`  // a job can be one permitted command, see Job.Once
	OnlyReads   bool `json:"onlyReads"`   // it can answer a question and change nothing
	Workspace   bool `json:"workspace"`   // it can use our own tools, see Job.Workspace
	Skills      bool `json:"skills"`      // it can read skills from the agent's owner, see Job.Skills
	Cost        Cost `json:"cost"`        // how we usually know what a run cost
}

// Cost says how we know what a run cost.
type Cost string

const (
	Reported  Cost = "reported"  // the tool said it
	Estimated Cost = "estimated" // we counted its tokens
	Unknown   Cost = "unknown"   // then the whole budget counts
)

// State is how a tool is doing on this computer. The server and the page use the same words. Whether there is
// a key is known apart from it.
type State string

const (
	Ready         State = "ready"
	Missing       State = "missing"
	TooOld        State = "tooOld"
	NeedsPackages State = "needsPackages"
	Unsupported   State = "unsupported" // agents can't work on this system
	Unclear       State = "unknown"
	OnlyFound     State = "found" // it's there, but this program may not start it, see OnlyPretend
)

// Found is what Look found. Detail is for people, and has no path and no name of a person.
type Found struct {
	State   State
	Version string
	Detail  string
	Models  []Model // empty if the tool has no list
}

// Model is one that a tool offers. The names come from outside.
type Model struct {
	Name   string
	Levels []string // how much it can think, from little to much
}

// Job is everything that one run needs. All paths are absolute and hold no links.
type Job struct {
	Program string   // the tool itself
	Helper  []string // our own program, with the arguments that make it call process.Helper

	Run     string // the run's ID
	Session string // the tool's session. If the tool chooses it itself, End has it
	// GoesOn means that the session is from an earlier run of the tool SessionOf. Spent is what it had cost
	// until then, in US$, or negative if nobody knows.
	GoesOn    bool
	SessionOf Name
	Spent     float64
	Used      *Tokens // what the session had used until then, or nil if nobody knows
	Folder    string  // our own folder for this run, for settings and records. The agent can't open it

	Copy   string   // the project's copy, where the agent works. Its .git stays closed
	Temp   string   // an empty folder for the agent, outside the copy
	Short  string   // a second one with a short path, or "". The tool's package makes it, and Launch removes it
	Skills string   // a folder with the accepted skills, or empty. The agent can read it, and never change it
	Closed []string // what the agent must not open, even if something else here would allow it

	// OnlyReads is for an agent that answers a question. It can read the copy, and nothing else.
	OnlyReads bool
	// Once is the only command of this job, after a person's yes. The agent can't change files itself. It
	// ends after the command, and if it starts the command a second time, the job ends at once.
	Once string

	Commands []string // permitted commands, such as "go test *"
	Read     []string // more folders that the agent may read
	Websites []string // the only websites that commands reach

	Instructions string // our rules and the agent's own instructions
	Task         string // the project's rules and the ticket
	Word         string // begins the line with a question, see Question. Empty if the agent may not ask

	Model  string        // empty for the tool's own choice
	Level  string        // how much it thinks. Empty for the tool's own choice
	Time   time.Duration // the longest time, also while the computer sleeps
	Budget float64       // the most it may cost, in US$

	Workspace *Server // our own tools for the workspace. Nil for none, and then the agent has no tools but the usual ones

	APIKey  func() string // nil without a key. A function, so that it's never printed
	Secrets []string      // more texts that must never appear in an event, such as the runner's own key
}

// Server is our own MCP server, the only one that a tool may ever connect to. The tool starts it. It runs
// outside the sandbox, so its command is always our own program. If it's missing, the agent works without it.
type Server struct {
	Name    string   // as the tool shows it to the agent
	Command []string // our own program and its arguments. No key is in there
	Tools   []string // exactly these, and no others
	// Socket is how that program reaches us, and Shut lets nobody else in from then on. Only a tool that works in an
	// area of ours needs them, because there the program is in the area too, and so are the agent's commands.
	Socket string
	Shut   func()
}

var (
	// ErrCannot means that this tool doesn't support what was asked.
	ErrCannot = errors.New("this coding tool can't do that")
	// ErrOtherSession means that the session belongs to another tool.
	ErrOtherSession = errors.New("this session belongs to another coding tool")
	// ErrNotTheRealOne means that this program may only start a pretend tool.
	ErrNotTheRealOne = errors.New("this program may only start a pretend coding tool, not the real one")
	// ErrOver means that the run doesn't take a text any more.
	ErrOver = errors.New("the agent has already finished")
)

// Start starts a job, if the tool can do it. If it returns an error, nothing runs, except if
// PerhapsStarted says otherwise. A job can be started only once, also after a crash.
func Start(t Tool, job Job) (Run, error) {
	can := t.Can()
	switch {
	case job.GoesOn && job.SessionOf != t.Name():
		return nil, ErrOtherSession
	case job.OnlyReads && !can.OnlyReads:
		return nil, fmt.Errorf("%w: only read", ErrCannot)
	case job.Once != "" && !can.OneCommand:
		return nil, fmt.Errorf("%w: allow one command", ErrCannot)
	case job.Workspace != nil && !can.Workspace:
		return nil, fmt.Errorf("%w: use the workspace", ErrCannot)
	case job.Workspace != nil && (job.OnlyReads || job.Once != ""):
		return nil, errors.New("who only reads, or runs one permitted command, can't use the workspace")
	case job.Workspace != nil && (job.Workspace.Name == "" || len(job.Workspace.Command) == 0 || len(job.Workspace.Tools) == 0):
		return nil, errors.New("our own tools need a name and a command")
	case job.OnlyReads && (job.Once != "" || job.GoesOn || job.Word != "" || len(job.Commands)+len(job.Read)+len(job.Websites) > 0 || job.Skills != ""):
		return nil, errors.New("who only reads gets no commands, folders, websites, skills or questions, and no earlier session")
	case job.Once != "" && len(job.Commands) > 0:
		return nil, errors.New("one permitted command and a list exclude each other")
	case job.Run == "" || job.Task == "" || job.Time <= 0 || !(job.Budget > 0):
		return nil, errors.New("a run, a task and both limits are needed")
	}
	return t.Start(job)
}

// PerhapsStarted says whether the tool may have worked although Start returned this error. Then nobody
// knows what it has cost.
func PerhapsStarted(err error) bool {
	return errors.Is(err, process.ErrHelperLost) || errors.Is(err, process.ErrStartedBefore)
}

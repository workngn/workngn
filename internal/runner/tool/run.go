package tool

import "workbench/internal/runner/process"

// Run is a started job. Read Events until it's closed, then call End.
type Run interface {
	// Events returns what happens, in order. The channel is closed when nothing of the run is left.
	Events() <-chan Event
	// Say gives the agent a text while it works. id is ours, and comes back in an event of the kind Heard
	// once the agent has the text. Without that event, it may never have read it. The error is ErrCannot or
	// ErrOver if nothing was sent.
	Say(id, text string) error
	// Stop ends the run for a person. It asks politely, and uses force after a while. It can be called at any
	// time and more than once.
	Stop()
	// End waits until nothing of the run is left.
	End() End
}

// Kind says what happened.
type Kind string

const (
	Said    Kind = "said"    // the agent wrote something
	Ran     Kind = "ran"     // it started a command
	Output  Kind = "output"  // what the command wrote
	Read    Kind = "read"    // it read a file
	Changed Kind = "changed" // it changed a file
	Refused Kind = "refused" // it wasn't allowed to do something
	Note    Kind = "note"    // a line from us
	Heard   Kind = "heard"   // it has a text from Say. This isn't a line of the log
)

// Event is one line of the log. It is already plain text without known secrets.
type Event struct {
	Kind    Kind   `json:"kind"`
	Text    string `json:"text,omitempty"` // for heard: the id
	File    string `json:"file,omitempty"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
	Failed  bool   `json:"failed,omitempty"`  // for output: the command ended with an error
	Cut     bool   `json:"cut,omitempty"`     // the beginning is missing
	Omitted int    `json:"omitted,omitempty"` // bytes left out at the start
}

// Ended is how a run ended.
type Ended string

const (
	Finished Ended = "finished"
	Failed   Ended = "failed"
	Stopped  Ended = "stopped"
)

// Reason says why a run failed or was stopped.
type Reason string

const (
	ByPerson   Reason = "person"
	TimeLimit  Reason = "time-limit"
	CostLimit  Reason = "cost-limit"
	TooMany    Reason = "too-many-programs"
	SignedOut  Reason = "signed-out"
	UsageLimit Reason = "usage-limit"
	WrongStart Reason = "wrong-start" // the tool loaded or did something else than we asked for
	NoResult   Reason = "no-result"   // it ended without saying how
	WithError  Reason = "error"
	LeftBehind Reason = "left-behind" // something still runs, so nobody may touch the copy
)

// End is how a run ended.
type End struct {
	State   Ended
	Reason  Reason
	Detail  string    // one line for people, already clean
	Message string    // the agent's last words
	Asked   *Question // only if it finished, and wants to go on after an answer
	Did     Did
	Version string // of the tool
	Session string // to go on with it later
	Model   string // the one that worked
	Turns   int
	Cost    float64 // in US$. If it isn't known, this is the whole budget
	How     Cost    // how we know the cost
	Spent   float64 // of the whole session with its earlier runs, in US$. Negative if it isn't known
	Tokens  *Tokens // of this run alone. Nil if nobody knows
	Used    *Tokens // of the whole session, for a tool that counts its earlier runs too. Nil if nobody knows
	Left    []process.Process
}

// Known says whether we know what the run cost, exactly or as an estimate.
func (e End) Known() bool { return e.How == Reported || e.How == Estimated }

// Question is what an agent asks before it can go on. An agent never waits for a person while its tool
// runs: it ends, and an answer starts it again later. All of it is text from the agent, and never more.
type Question struct {
	Text    string
	Choices []string
	// Command is what the agent would like to run, and Website what the command needs. With a command, the
	// answer is yes or no, and only the runner decides if a yes can open it. Text is then the reason.
	Command string
	Website string
	// Call is the number of a call of a connected tool that a person has to allow. The server has stored it.
	Call int
}

// Did is what we saw the agent do ourselves, so it's more than its own word.
type Did struct {
	Ran          int       // commands that ran to their end
	Commands     []Command // the last different ones, each as it ended the last time
	ChangedAfter bool      // it changed files after the last command
}

// Command is one that the agent ran.
type Command struct {
	Text   string
	Failed bool
}

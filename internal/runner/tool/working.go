package tool

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"workbench/internal/runner/area"
	"workbench/internal/runner/process"
)

// Times that tests make shorter.
var (
	grace  = 10 * time.Second // after a polite request to stop
	linger = 30 * time.Second // after the result, until the program must be gone
	begins = 3 * time.Minute  // instead of linger, if a message can still start another turn
	pause  = 2 * time.Second  // after the polite word of a Canceller
	tick   = time.Second
)

// ShortTimes is for the tests of a tool's package, before they start anything.
func ShortTimes(forGrace, forLinger, forTick time.Duration) {
	if testing.Testing() {
		grace, linger, tick = forGrace, forLinger, forTick
	}
}

// Language is what only the package of a tool knows: how to talk to its program.
type Language interface {
	// Task is what the program gets first, and Message a later text with our ID. Both are written as they are.
	// Message is only called if the tool can take messages.
	Task(text string) []byte
	Message(id, text string) []byte
	// Read follows what the program writes, until it closes its output. It passes on what happens, and calls
	// Wrong at once if the tool isn't as the job says.
	Read(from io.Reader, to *Working) Seen
}

// Canceller is a Language with a polite word for the end. The program gets it a moment before it's asked to stop
// like every other. Cancel returns nothing if there is nothing to cancel yet.
type Canceller interface{ Cancel() []byte }

// Seen is what a tool's package learned while reading. The texts come as they are, and Working cleans them.
type Seen struct {
	Version string
	Model   string
	Session string // if the tool chose it. Otherwise it's the one of the job
	Wrong   string // why this isn't what we asked for
	Ended   bool   // the tool said how it ended
	Result  string // what it said then
	Own     string // our own words instead, if we know better
	Why     Reason // SignedOut, UsageLimit or CostLimit, if the tool named one of these
	Turns   int
	Cost    float64 // of this run alone, as far as we know
	How     Cost
	Spent   float64 // of the whole session
	Tokens  *Tokens // of this run alone, or nil
	Used    *Tokens // of the whole session, or nil
	Worked  bool    // the model answered, so it can't have been free
	Free    bool    // except for a model on this computer
	Asked   *Question
	Message string // the last words, already clean
	Did     Did
}

// Working is the Run of every tool: a program with its limits. It ends the program when it has to, and
// decides at the end how the run went. What the program writes, it leaves to the Language.
type Working struct {
	Job  Job
	Hide *Hider

	name     Name
	messages bool // whether the tool can take them
	language Language
	program  *process.Running
	events   chan Event
	over     chan struct{}
	end      End

	mu      sync.Mutex
	stopped Reason // why we asked it to stop
	asked   Reason // the first reason why somebody wanted it to stop, also after a good end
	good    bool   // it finished well, so a later stop doesn't change how it ended
	ending  bool   // we asked it to stop, for whatever reason, so its exit code says nothing

	inbox   chan []byte
	closed  chan struct{}   // no message goes in any more
	said    map[string]bool // the messages that went in, and that it hasn't repeated yet
	turn    int             // more than 0 if a message started another turn after a result
	unknown bool            // we said that it wrote something new
	cutOff  bool            // we ended it while a message could have been at work, so its cost isn't known
}

const mostInbox = 100 // more than the server ever sends to one run

// RecordPath is where a run's list of programs is, for process.CleanUp after a crash.
func RecordPath(folder string) string { return filepath.Join(folder, "processes.json") }

func (job Job) removeShort() {
	if job.Short != "" {
		os.RemoveAll(job.Short) // the system empties its place too, if we can't
	}
}

// Launch starts the program of a tool for a job that the tool's package has checked. closed says
// what closes the program off, see the package area. home is the person's
// home folder, which nobody else sees. If it returns an error, nothing runs, except if PerhapsStarted says
// otherwise.
func Launch(t Tool, job Job, closed area.Kind, home string, arguments, environment []string, language Language) (_ Run, err error) {
	defer func() {
		if err != nil {
			job.removeShort()
		}
	}()
	if err := OnlyPretend(job.Program); err != nil {
		return nil, err
	}
	hide := NewHider(home, job.Secrets...)
	if job.APIKey != nil {
		hide.add(job.APIKey())
	}
	folders := []string{job.Temp}
	if job.Short != "" {
		folders = append(folders, job.Short) // a program that the agent left behind can work there too
	}
	program, err := process.Start(process.Command{
		Helper: job.Helper, Area: closed, Run: job.Run, Record: RecordPath(job.Folder),
		Path: job.Program, Args: arguments, Env: environment, Folder: job.Copy, Folders: folders, Grace: grace,
		Longest: job.Time + 2*grace, // we stop it earlier, unless something froze us
	})
	if err != nil {
		return nil, err
	}
	r := &Working{Job: job, Hide: hide, name: t.Name(), messages: t.Can().Messages, language: language, program: program,
		events: make(chan Event), over: make(chan struct{}),
		inbox: make(chan []byte, mostInbox), closed: make(chan struct{}), said: map[string]bool{}}
	r.follow()
	return r, nil
}

func (r *Working) follow() {
	go func() {
		// The program may never read this, so it can't hold up anything else.
		r.program.Stdin.Write(r.language.Task(r.Job.Task))
		for {
			select {
			case message := <-r.inbox:
				r.program.Stdin.Write(message)
			case <-r.closed:
				return
			case <-r.over:
				return
			}
		}
	}()
	now := time.Now()
	go r.watchTime(now, now.Round(0))
	problems := make(chan string, 1)
	go func() {
		// Some programs manage their own sign-in. We don't know what private
		// details to hide in their diagnostics, so only drain the pipe.
		if private, ok := r.language.(interface{ DiscardStderr() bool }); ok && private.DiscardStderr() {
			io.Copy(io.Discard, r.program.Stderr)
			problems <- ""
			return
		}
		text, _ := r.Hide.last(r.program.Stderr, mostRead, mostErrors)
		problems <- text
	}()
	go func() {
		defer close(r.over)
		defer close(r.events)
		seen := r.language.Read(r.program.Stdout, r)
		ended := r.program.Wait()
		r.program.Stdin.Close()
		r.Job.removeShort()
		r.end = r.judge(seen, ended, <-problems)
	}()
}

// Say sends a message to the working agent. It reads it when its current commands have ended. A message
// that came just before the end can get lost, so only an event of the kind Heard says that the agent has
// it. id is a new UUID.
func (r *Working) Say(id, text string) error {
	if !r.messages {
		return ErrCannot
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.closed:
		return ErrOver
	default:
	}
	if r.ending {
		return ErrOver
	}
	select {
	case r.inbox <- r.language.Message(id, text):
		r.said[id] = true
		return nil
	default:
		return errors.New("too many messages at once")
	}
}

// Events returns what happens, in order. The channel is closed when nothing of the run is left.
func (r *Working) Events() <-chan Event { return r.events }

// End waits until nothing of the run is left.
func (r *Working) End() End { <-r.over; return r.end }

// Stop ends the run for a person. It asks politely, and uses force after ten seconds.
func (r *Working) Stop() { r.stop(ByPerson) }

func (r *Working) stop(why Reason) {
	r.mu.Lock()
	if r.stopped == "" && !r.good {
		r.stopped = why
	}
	if r.asked == "" {
		r.asked = why
	}
	again := r.ending
	r.ending = true
	r.mu.Unlock()
	if c, ok := r.language.(Canceller); ok && !again {
		if word := c.Cancel(); word != nil {
			r.Send(word)
			time.AfterFunc(min(pause, grace), r.program.Stop)
			return
		}
	}
	r.program.Stop()
}

// watchTime stops the run when its time is over.
func (r *Working) watchTime(start, onTheWall time.Time) {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-r.over:
			return
		case now := <-ticker.C:
			if passed(now, start, onTheWall) >= r.Job.Time {
				r.stop(TimeLimit)
				return
			}
		}
	}
}

// passed is the time since the start. Clocks that count for a program stand still while the computer
// sleeps, so the clock on the wall counts too.
func passed(now, start, onTheWall time.Time) time.Duration {
	return max(now.Sub(start), now.Round(0).Sub(onTheWall))
}

// The rest is for a Language, while it reads.

// Tell passes on what happened. An unknown kind of event can come hundreds of times, so the log has one line about
// all of them.
func (r *Working) Tell(e Event) {
	if e == r.name.UnknownEvent() {
		r.mu.Lock()
		again := r.unknown
		r.unknown = true
		r.mu.Unlock()
		if again {
			return
		}
	}
	r.events <- e
}

// Wrong ends the program at once, before the agent does anything. Seen says why.
func (r *Working) Wrong() { r.program.Kill() }

// Send writes to the program, for a tool whose program answers to what we say. After the result, or if the
// program doesn't read any more, nothing is sent.
func (r *Working) Send(line []byte) {
	select {
	case <-r.closed:
		return
	default:
	}
	select {
	case r.inbox <- line:
	case <-r.closed:
	case <-r.over:
	default:
	}
}

// TooMuch stops the run at its cost limit, for a tool that doesn't know the limit itself.
func (r *Working) TooMuch() { r.stop(CostLimit) }

// Heard says if this is a message from Say that the tool confirms for the first time.
func (r *Working) Heard(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	was := r.said[id]
	if was {
		r.said[id] = false
	}
	return was
}

// AnotherTurn is for an agent that works after a result. That can only be because of a message. So it
// hasn't finished yet.
func (r *Working) AnotherTurn() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.said) == 0 {
		return false
	}
	r.good = false
	if r.stopped == "" {
		r.stopped = r.asked
	}
	r.turn++
	return true
}

// Result lets the program go. Before the result, closing its input could end it early.
func (r *Working) Result(good bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.good = r.stopped == "" && good
	select {
	case <-r.closed:
	default:
		close(r.closed)
		go r.program.Stdin.Close()
	}
	// A message that it didn't read before the result starts another turn, and that can need a moment.
	wait, turn, waits := linger, r.turn, false
	for _, unheard := range r.said {
		waits = waits || unheard
	}
	if waits {
		wait = begins
	}
	time.AfterFunc(wait, func() {
		select {
		case <-r.over:
			return
		default:
		}
		r.mu.Lock()
		now := r.turn
		r.cutOff = r.cutOff || now == turn && waits
		r.mu.Unlock()
		if now == turn { // otherwise it works again, and the next result counts
			r.stop("")
		}
	})
}

// judge decides how the run ended, from everything together.
func (r *Working) judge(s Seen, ended process.End, problems string) End {
	r.mu.Lock()
	stopped, good, ending := r.stopped, r.good, r.ending
	if r.cutOff {
		s.How, s.Tokens, s.Used = Unknown, nil, nil
	}
	r.mu.Unlock()

	end := End{State: Failed, Message: s.Message, Did: s.Did, Left: ended.Left, Version: Short(s.Version), Model: Short(s.Model),
		Session: r.Job.Session, Turns: s.Turns, Cost: s.Cost, How: s.How, Spent: s.Spent, Tokens: s.Tokens, Used: s.Used}
	if s.Session != "" {
		end.Session = s.Session
	}
	// An answer from the model is never free.
	if !end.Known() || s.Worked && !s.Free && end.Cost == 0 {
		end.Cost, end.How, end.Spent = max(r.Job.Budget, end.Cost), Unknown, -1
	}
	if end.Tokens != nil && (!end.Tokens.good() || s.Worked && end.Tokens.Input == 0) { // a model that answers has read something
		end.Tokens = nil
	}
	detail := func(texts ...string) string {
		for _, text := range texts {
			if text = Short(r.Hide.Clean(text)); text != "" {
				return text
			}
		}
		return ""
	}
	// Nobody may take the program's words for ours.
	quote := func(text string) string {
		if text = Short(text); text != "" {
			text = r.name.Title() + " said: " + text
		}
		return text
	}
	said, problems := "", quote(problems)
	if s.Ended && !good {
		if said = s.Own; said == "" {
			said = quote(s.Result)
		}
	}

	switch {
	case len(ended.Left) > 0:
		end.Reason, end.Detail = LeftBehind, "A program of this run couldn't be ended."
		// We didn't try to end these, because they may be the person's own, such as an editor.
		if !slices.ContainsFunc(ended.Left, func(p process.Process) bool { return p.Holds == "" }) {
			end.Detail = detail(ended.Left[0].Name, "A program") + " still has the run's files open. Close it, and the work can be saved."
		}
	case s.Wrong != "":
		did := "start"
		if s.Worked {
			did = "work"
		}
		end.Reason, end.Detail = WrongStart, r.name.Title()+" didn't "+did+" as we asked: "+detail(s.Wrong)+"."
	case good && (ended.Code == 0 || ending):
		end.State = Finished
		if s.Asked != nil {
			end.Asked = &Question{Text: r.Hide.Clean(s.Asked.Text), Command: r.Hide.Clean(s.Asked.Command)}
			for _, choice := range s.Asked.Choices {
				end.Asked.Choices = append(end.Asked.Choices, r.Hide.Clean(choice))
			}
		}
	case stopped != "":
		end.State, end.Reason = Stopped, stopped
	case ended.TooLong:
		end.State, end.Reason = Stopped, TimeLimit
	case ended.TooMany > 0:
		end.State, end.Reason = Stopped, TooMany
		end.Detail = fmt.Sprintf("It had %d programs at once, which is too many for one run.", ended.TooMany)
	case s.Why == CostLimit:
		end.State, end.Reason = Stopped, CostLimit
	case s.Why != "":
		end.Reason, end.Detail = s.Why, detail(said)
	case ended.NoRoom:
		end.Reason, end.Detail = TooMany, "Too many programs are running on this computer. Close some and try again."
	case !s.Ended:
		end.Reason, end.Detail = NoResult, detail(problems, r.name.Title()+" ended without a result.")
	default:
		end.Reason, end.Detail = WithError, detail(said, problems, r.name.Title()+" ended with an error.")
	}
	return end
}

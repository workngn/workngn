package runner

import (
	"context"
	"errors"
	"strings"
	"sync"

	"workbench/internal/runner/area"
	"workbench/internal/runner/copies"
	"workbench/internal/runner/tool"
)

// preparing is a run whose agent hasn't started yet. Making the copy and installing packages can take
// minutes. If the worker waited for it, the server would give up the run, and nobody could stop it. So
// this counts as the agent from the beginning, and passes on what the real one does.
type preparing struct {
	events chan tool.Event
	over   chan struct{}
	end    tool.End // once over is closed
	cancel context.CancelFunc

	mu      sync.Mutex
	stopped bool
	started agent
	said    [][2]string // messages for the agent, until it starts: the ID and the text
}

func startPreparing(ctx context.Context, begin func(ctx context.Context, tell func(tool.Event)) (agent, error)) *preparing {
	ctx, cancel := context.WithCancel(ctx)
	p := &preparing{events: make(chan tool.Event), over: make(chan struct{}), cancel: cancel}
	go func() {
		defer cancel()
		defer close(p.over)
		defer close(p.events)
		started, err := begin(ctx, func(event tool.Event) { p.events <- event })
		p.mu.Lock()
		stopped := p.stopped
		if err == nil {
			p.started = started
			for _, one := range p.said {
				_ = started.Say(one[0], one[1]) // it's new, so it takes them
			}
		}
		p.mu.Unlock()
		if err != nil {
			p.end = notStarted(err, stopped)
			return
		}
		if stopped {
			started.Stop()
		}
		for event := range started.Events() {
			p.events <- event
		}
		p.end = started.End()
	}()
	return p
}

// noCopyWords are for the ticket. The computer's owner and everybody else read them there, so they say
// who can do it. The error itself can name a file, and the server never learns one.
var noCopyWords = map[error]string{
	copies.ErrNoCommit:  "the project has no commit yet. The computer's owner can make the first one.",
	copies.ErrDetached:  "no branch is open in the project. The computer's owner can switch to one.",
	copies.ErrSubmodule: "the project contains a Git submodule, and those can't be copied yet. The computer's owner can choose a branch without one.",
}

// notStarted is the end of a run where no agent ever worked, so it cost nothing. The error can name a
// path or a command from the rules, and the server never learns one. The computer shows it.
func notStarted(err error, stopped bool) tool.End {
	how := tool.Reported // nothing, and that is certain
	if tool.PerhapsStarted(err) {
		how = tool.Unknown
	}
	var earlier cantContinue
	var none noCopy
	switch {
	case stopped:
		return tool.End{State: tool.Stopped, Reason: tool.ByPerson, How: how}
	case errors.As(err, &earlier):
		return tool.End{State: tool.Failed, Reason: earlier.reason, How: how}
	case errors.As(err, &none) && errors.Is(none.error, copies.ErrNoName): // the Mac app shows nothing of what a terminal does, so the ticket says it
		return tool.End{State: tool.Failed, Reason: "no-start", Detail: "It didn't start. " + strings.Replace(copies.ErrNoName.Error(), "this computer", "its computer", 1) + ".", How: how}
	case errors.As(err, &none) && errors.As(none.error, new(notPrepared)):
		return tool.End{State: tool.Failed, Reason: "no-start", Detail: "It didn't start, because the command that prepares the project didn't work. The computer's owner can try it in the project, and change it in the project's rules. Then retry.", How: how}
	case errors.As(err, &none):
		for cause, words := range noCopyWords {
			if errors.Is(none.error, cause) {
				return tool.End{State: tool.Failed, Reason: "no-start", Detail: "It didn't start, because " + words + " Then retry.", How: how}
			}
		}
		return tool.End{State: tool.Failed, Reason: "no-copy", How: how}
	case errors.As(err, new(noSkills)):
		return tool.End{State: tool.Failed, Reason: "no-skills", How: how}
	case errors.As(err, new(noSecrets)):
		return tool.End{State: tool.Failed, Reason: "no-secrets", How: how}
	case errors.As(err, new(noKey)):
		return tool.End{State: tool.Failed, Reason: "no-key", How: how}
	case errors.Is(err, area.ErrOpen):
		return tool.End{State: tool.Failed, Reason: "own-workngn", How: how}
	}
	return tool.End{State: tool.Failed, Reason: "no-start", How: how}
}

func (p *preparing) Events() <-chan tool.Event { return p.events }
func (p *preparing) End() tool.End             { <-p.over; return p.end }

// Say keeps the message until the agent has started. Then it comes right after the task.
func (p *preparing) Say(id, text string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.started != nil {
		return p.started.Say(id, text)
	}
	if p.stopped {
		return tool.ErrOver
	}
	p.said = append(p.said, [2]string{id, text})
	return nil
}

func (p *preparing) Stop() {
	p.mu.Lock()
	p.stopped = true
	started := p.started
	p.mu.Unlock()
	p.cancel()
	if started != nil {
		started.Stop()
	}
}

package runner

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

const (
	sendEvery  = time.Second // so people can follow the agent
	mostLines  = 100         // in one request
	mostBytes  = 512 << 10   // of text in one request, before it's packed
	journalMax = 10 << 20    // bytes for one run. The server keeps no more either
)

// journal is the log of one run. It keeps the lines until the server has them. So a lost connection only
// delays them.
type journal struct {
	path    string // where to send it
	sending sync.Mutex
	mu      sync.Mutex
	lines   []api.RunLogLine
	last    int // the number of the newest line
	size    int
	full    bool
	passed  map[string]int // messages that went to the agent: our ID, and the server's number
	heard   []int          // the agent has them, and the server doesn't know yet
}

// pass sends the messages to the agent that it didn't get before. Whether it has them comes later, as an
// event.
func (j *journal) pass(to agent, messages []api.RunMessageForAgent) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, one := range messages {
		if slices.Contains(slices.Collect(maps.Values(j.passed)), one.Number) {
			continue
		}
		text, err := forWorking(one)
		if err != nil {
			return err
		}
		id := newUUID()
		if err := to.Say(id, text); err != nil {
			return nil // it has just finished, and the server knows what to do with the rest
		}
		if j.passed == nil {
			j.passed = map[string]int{}
		}
		j.passed[id] = one.Number
	}
	return nil
}

func (j *journal) add(event tool.Event) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if event.Kind == tool.Heard {
		number, ok := j.passed[event.Text]
		if !ok {
			return
		}
		j.heard = append(j.heard, number)
		event = tool.Event{Kind: tool.Note, Text: "The agent got a message that someone sent to it."}
	}
	if j.full {
		return
	}
	if j.size += len(event.Text) + len(event.File) + 50; j.size > journalMax-1000 {
		j.full = true
		event = tool.Event{Kind: tool.Note, Text: "The log is full, so the rest isn't shown."}
	}
	j.last++
	j.lines = append(j.lines, api.RunLogLine{
		Number: j.last, HappenedAt: time.Now(), Kind: api.RunLogLineKind(event.Kind), Text: strings.ToValidUTF8(event.Text, ""), File: strings.ToValidUTF8(event.File, ""),
		Added: event.Added, Removed: event.Removed, Failed: event.Failed, Cut: event.Cut,
	})
}

// next returns the oldest lines that fit into one request.
func (j *journal) next() []api.RunLogLine {
	j.mu.Lock()
	defer j.mu.Unlock()
	count, size := 0, 0
	for _, line := range j.lines[:min(len(j.lines), mostLines)] {
		if size += len(line.Text) + len(line.File); size > mostBytes && count > 0 {
			break
		}
		count++
	}
	return j.lines[:count:count]
}

// send sends everything that is there. If the server clearly refuses a part, that part is gone: a log must
// never keep a run from ending.
func (j *journal) send(ctx context.Context, server server) error {
	j.sending.Lock()
	defer j.sending.Unlock()
	for {
		lines := j.next()
		if len(lines) == 0 {
			return j.sendHeard(ctx, server)
		}
		err := server.ask(ctx, "POST", j.path, api.NewRunLog{Lines: lines}, http.StatusNoContent, nil)
		if err != nil && !refusedWith(err, api.NotFound) && !refusedWith(err, api.InvalidRequest) {
			return err
		}
		j.mu.Lock()
		j.lines = j.lines[len(lines):]
		j.mu.Unlock()
	}
}

func (j *journal) sendHeard(ctx context.Context, server server) error {
	j.mu.Lock()
	heard := slices.Clone(j.heard)
	j.mu.Unlock()
	if len(heard) == 0 {
		return nil
	}
	err := server.ask(ctx, "POST", strings.TrimSuffix(j.path, "/log")+"/heard", api.RunHeard{Messages: heard}, http.StatusNoContent, nil)
	if err != nil && !refusedWith(err, api.NotFound) && !refusedWith(err, api.InvalidRequest) {
		return err
	}
	j.mu.Lock()
	j.heard = j.heard[len(heard):]
	j.mu.Unlock()
	return nil
}

// follow writes down everything that the agent does, until it has ended. It sends it about once a second.
func (j *journal) follow(ctx context.Context, server server, started agent) tool.End {
	ctx, stop := context.WithCancel(ctx)
	var sender sync.WaitGroup
	sender.Go(func() {
		for ctx.Err() == nil {
			_ = j.send(ctx, server) // it tries again, and once more before the run's end is told
			select {
			case <-ctx.Done():
			case <-time.After(sendEvery):
			}
		}
	})
	for event := range started.Events() {
		j.add(event)
	}
	end := started.End()
	stop()
	sender.Wait()
	return end
}

package runner

import (
	"context"
	"fmt"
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
	path string // where to send it
	RunLog
	mu     sync.Mutex
	passed map[string]int // messages that went to the agent: our ID, and the server's number
	heard  []int          // the agent has them, and the server doesn't know yet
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
	j.Append(event)
}

// RunLog numbers clean events and keeps unsent batches for retries.
// Keep the last part back so its numbers can still change if the log fills up.
type RunLog struct {
	sending             sync.Mutex
	lock                sync.Mutex
	lines, tail         []api.RunLogLine
	last, size, omitted int
}

const almostFull = "The log is almost full. The rest comes when the agent has ended."

func logBytes(line api.RunLogLine) int { return len(line.Text) + len(line.File) + 50 }

// Append takes an event after the tool has hidden secrets.
func (j *RunLog) Append(event tool.Event) {
	j.lock.Lock()
	defer j.lock.Unlock()
	text := strings.ToValidUTF8(event.Text, "")
	if event.Omitted > 0 {
		text = fmt.Sprintf("[%d bytes left out]\n", event.Omitted) + text
	}
	line := api.RunLogLine{
		HappenedAt: time.Now(), Kind: api.RunLogLineKind(event.Kind), Text: text, File: strings.ToValidUTF8(event.File, ""),
		Added: event.Added, Removed: event.Removed, Failed: event.Failed, Cut: event.Cut,
	}
	j.size += logBytes(line)
	if j.size <= journalMax-(128<<10) && len(j.tail) == 0 && j.omitted == 0 {
		j.number(line)
		return
	}
	if len(j.tail) == 0 && j.omitted == 0 {
		// Otherwise people would think that the agent stands still.
		note := api.RunLogLine{Kind: "note", HappenedAt: line.HappenedAt, Text: almostFull}
		j.number(note)
		j.size += logBytes(note)
	}
	j.tail = append(j.tail, line)
	if j.size > journalMax && j.omitted == 0 {
		// This note stays private until Finish knows the count.
		j.number(api.RunLogLine{Kind: "note", HappenedAt: j.tail[0].HappenedAt})
		j.size += 100 // including the note's number and text
	}
	for j.size > journalMax && len(j.tail) > 0 {
		j.size -= logBytes(j.tail[0])
		j.tail[0] = api.RunLogLine{}
		j.tail = j.tail[1:]
		j.omitted++
	}
}

func (j *RunLog) number(line api.RunLogLine) {
	j.last++
	line.Number = j.last
	j.lines = append(j.lines, line)
}

// Finish makes the final count and the retained end available for sending.
func (j *RunLog) Finish() {
	j.lock.Lock()
	defer j.lock.Unlock()
	if j.omitted > 0 {
		noun := "lines"
		if j.omitted == 1 {
			noun = "line"
		}
		j.lines[len(j.lines)-1].Text = fmt.Sprintf("%d %s left out because the log is full.", j.omitted, noun)
		j.omitted = 0
	}
	for _, line := range j.tail {
		j.number(line)
	}
	j.tail = nil
}

// next returns the oldest lines that fit into one request.
func (j *RunLog) next() []api.RunLogLine {
	j.lock.Lock()
	defer j.lock.Unlock()
	count, size := 0, 0
	ready := len(j.lines)
	if j.omitted > 0 {
		ready--
	}
	for _, line := range j.lines[:min(ready, mostLines)] {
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
	err := j.Send(func(body api.NewRunLog) error {
		return server.ask(ctx, "POST", j.path, body, http.StatusNoContent, nil)
	})
	if err != nil {
		return err
	}
	return j.sendHeard(ctx, server)
}

// Send retries the oldest unconfirmed batch first.
func (j *RunLog) Send(post func(api.NewRunLog) error) error {
	j.sending.Lock()
	defer j.sending.Unlock()
	for {
		lines := j.next()
		if len(lines) == 0 {
			return nil
		}
		err := post(api.NewRunLog{Lines: lines})
		if err != nil && !refusedWith(err, api.NotFound) && !refusedWith(err, api.InvalidRequest) {
			return err
		}
		j.lock.Lock()
		j.lines = j.lines[len(lines):]
		j.lock.Unlock()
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
	j.Finish()
	return end
}

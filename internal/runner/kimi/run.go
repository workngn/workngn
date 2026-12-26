package kimi

import (
	"bufio"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"workbench/internal/runner/relay"
	"workbench/internal/runner/tool"
)

// The numbers of our requests. Kimi repeats them in its answers.
const (
	hello = iota + 1
	openSession
	chooseModel
	giveTask
)

// How long a request may still take after Kimi's last word, so that we know its cost.
const lastRequest = 5 * time.Second

// language is how we talk to Kimi. We ask one thing after the other, and the task is the last: before it,
// we know that it has our model and our rules, and nothing has cost anything.
type language struct {
	job   work
	relay *relay.Relay

	mu      sync.Mutex
	session string // empty until the agent works
}

func line(of table) []byte {
	of["jsonrpc"] = "2.0"
	text, _ := json.Marshal(of) // only texts and numbers, so it never fails
	return append(text, '\n')
}

func request(id int, method string, params table) []byte {
	return line(table{"id": id, "method": method, "params": params})
}

// Task says hello. The task itself follows in Read. We offer no files, no terminal and no form. With
// notices, Kimi tells apart what the model says and what it says itself, such as that it tries again.
func (l *language) Task(string) []byte {
	return request(hello, "initialize", table{"protocolVersion": 1, "clientInfo": table{"name": "workbench_runner", "title": "Workbench", "version": "1"},
		"clientCapabilities": table{"fs": table{"readTextFile": false, "writeTextFile": false}, "terminal": false, "session": table{"notices": table{}}}})
}

// Message is never called, see Can.
func (l *language) Message(string, string) []byte { return nil }

// Cancel is the polite word before the program ends.
func (l *language) Cancel() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.session == "" {
		return nil
	}
	return line(table{"method": "session/cancel", "params": table{"sessionId": l.session}})
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *problem        `json:"error"`
	Params struct {
		Session string `json:"sessionId"`
		Update  update `json:"update"`
		// The next two are for a question about a tool.
		Call    update   `json:"toolCall"`
		Options []choice `json:"options"`
	} `json:"params"`
}

type problem struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (p problem) why() tool.Reason {
	var data struct {
		Code string `json:"code"`
	}
	json.Unmarshal(p.Data, &data)
	switch {
	case p.Code == -32000 || data.Code == "provider.auth_error":
		return tool.SignedOut
	case data.Code == "provider.rate_limit":
		return tool.UsageLimit
	}
	return ""
}

// options is a part of the answers that open a session and choose a model.
type options []struct {
	ID      string          `json:"id"`
	Current json.RawMessage `json:"currentValue"`
	Options []struct {
		Value string `json:"value"`
	} `json:"options"`
}

// check looks for what isn't ours. Before we choose the model, another one may be the current one.
func (o options) check(chosen bool) string {
	seen := map[string]bool{}
	for _, one := range o {
		seen[one.ID] = true
		var current string
		json.Unmarshal(one.Current, &current)
		switch one.ID {
		case "model":
			if len(one.Options) != 1 || one.Options[0].Value != model {
				return "it knows other models than ours"
			}
			if chosen && current != model {
				return "it chose the model " + tool.Short(current)
			}
		case "mode":
			if current != mode {
				return "it doesn't ask before it uses a tool"
			}
		}
	}
	if !seen["model"] || !seen["mode"] {
		return "it doesn't say which model and rules count"
	}
	return ""
}

// Read follows the messages until the program closes its output.
func (l *language) Read(from io.Reader, to *tool.Working) (seen tool.Seen) {
	job := l.job
	t := translator{job: job, hide: to.Hide, calls: map[string]call{}}
	lines := bufio.NewReaderSize(from, 64<<10)
	begun, skipped, good := false, 0, false
	over, ended := make(chan struct{}), make(chan struct{})
	go func() {
		select {
		case <-l.relay.Full:
			to.TooMuch()
		case <-l.relay.Broken:
			select {
			case <-ended: // it has said how it went, and needs no more requests
			default:
				to.Wrong() // without the AI service, it could only try again until its time is over
			}
		case <-over:
		}
	}()
	defer func() {
		close(over)
		wait := time.Duration(0)
		if seen.Ended {
			wait = lastRequest
		}
		if l.relay.IsBroken() && seen.Wrong == "" && !good {
			seen.Ended, seen.Why, seen.Result = true, tool.WithError, "The runner's connection between Kimi and the AI service broke."
		}
		l.relay.Close(wait)
		cost, known, answered := l.relay.Sum()
		seen.Did, seen.How, seen.Free, seen.Worked = t.did, tool.Unknown, job.service.Free, answered
		seen.Tokens = l.relay.Tokens()
		if seen.Cost = cost; known {
			seen.How, seen.Spent = tool.Estimated, cost
			if job.GoesOn {
				if seen.Spent += job.Spent; job.Spent < 0 {
					seen.Spent = -1
				}
			}
		}
	}()
	wrong := func(why string) {
		seen.Wrong = why
		to.Wrong()
	}
	tell := func(events []tool.Event) {
		for _, e := range events {
			if e.Kind == tool.Said {
				seen.Message, seen.Asked = e.Text, t.asked
			}
			to.Tell(e)
		}
	}
	// Until the agent works, everything must be as we expect.
	first := func(m message, what any) bool {
		if m.Error != nil {
			wrong(m.Error.Message)
		} else if json.Unmarshal(m.Result, what) != nil {
			wrong("we can't read its answer")
		} else {
			return true
		}
		return false
	}
	session, next := "", hello // the answer that comes next
	answers := func(m message) {
		var id int
		if json.Unmarshal(m.ID, &id); id != next {
			return
		}
		next++
		switch id {
		case hello:
			var got struct {
				Protocol int `json:"protocolVersion"`
				Agent    struct {
					Version string `json:"version"`
				} `json:"agentInfo"`
			}
			if !first(m, &got) {
				return
			}
			if seen.Version = got.Agent.Version; got.Agent.Version != Version || got.Protocol != 1 {
				wrong("we need version " + Version)
				return
			}
			method, params := "session/new", table{"cwd": job.Copy, "mcpServers": []string{}}
			if job.GoesOn {
				method, params["sessionId"] = "session/resume", job.Session
			}
			to.Send(request(openSession, method, params))
		case openSession:
			var got struct {
				Session string  `json:"sessionId"`
				Options options `json:"configOptions"`
			}
			if !first(m, &got) {
				return
			}
			if session = got.Session; job.GoesOn {
				session = job.Session // it doesn't repeat it
			}
			if !sessionID.MatchString(session) {
				wrong("it has no session")
				return
			}
			if why := got.Options.check(false); why != "" {
				wrong(why)
				return
			}
			if err := job.remember(session); err != nil {
				wrong("we can't note its session")
				return
			}
			seen.Session = session
			to.Send(request(chooseModel, "session/set_config_option", table{"sessionId": session, "configId": "model", "value": model}))
		case chooseModel:
			var got struct {
				Options options `json:"configOptions"`
			}
			if !first(m, &got) {
				return
			}
			if why := got.Options.check(true); why != "" {
				wrong(why)
				return
			}
			seen.Model, seen.Turns, begun = job.service.Model, 1, true
			l.mu.Lock()
			l.session = session
			l.mu.Unlock()
			task := job.Task
			if strings.HasPrefix(strings.TrimSpace(task), "/") { // that would be a command of Kimi
				task = "Your task:\n" + task
			}
			to.Send(request(giveTask, "session/prompt", table{"sessionId": session, "prompt": []table{{"type": "text", "text": task}}}))
		case giveTask:
			var got struct {
				Why string `json:"stopReason"`
			}
			json.Unmarshal(m.Result, &got)
			tell(t.said())
			seen.Ended = true
			switch {
			case l.relay.IsFull() && (m.Error != nil || got.Why != "end_turn"):
				seen.Why = tool.CostLimit
			case m.Error != nil:
				seen.Result, seen.Why = m.Error.Message, m.Error.why()
			case got.Why == "max_tokens":
				seen.Result = "The model's answer was too long."
			case got.Why == "refusal":
				seen.Result = "The model refused to answer."
			}
			good = m.Error == nil && got.Why == "end_turn"
			close(ended)
			to.Result(good)
		}
	}
	for {
		line, tooLong, err := tool.ReadLine(lines)
		if err != nil {
			if seen.Wrong == "" {
				tell(t.said())
			}
			return seen
		}
		if seen.Wrong != "" || seen.Ended || len(line) == 0 && !tooLong {
			continue
		}
		var m message
		if tooLong || json.Unmarshal(line, &m) != nil {
			if m.Method == "session/update" && begun { // rather end it than miss what it does
				wrong("we can't read what it does")
				continue
			}
			if !begun && !tooLong {
				wrong("we can't read its answer")
				continue
			}
			if skipped++; skipped == 1 {
				to.Tell(tool.Event{Kind: tool.Note, Text: "Kimi wrote something that we can't read. It isn't shown here."})
			}
			continue
		}
		asks := len(m.ID) > 0 && string(m.ID) != "null" && m.Method != ""
		switch {
		case m.Method == "session/request_permission" && asks:
			if !begun || m.Params.Session != session {
				to.Send(answer(m, "reject"))
				wrong("it asked before the task, or for another agent")
				continue
			}
			yes, events, strange := t.asks(m.Params.Call, m.Params.Options)
			if yes {
				to.Send(answer(m, "approve_once"))
			} else {
				to.Send(answer(m, "reject"))
			}
			tell(events)
			if strange != "" {
				wrong(strange)
			}
		case asks:
			to.Send(no(m))
			to.Tell(tool.Event{Kind: tool.Note, Text: "Kimi asked for something that nobody answers here (" + tool.Short(m.Method) + "). It was refused."})
		case m.Method == "":
			answers(m)
		case m.Method != "session/update":
		case session != "" && m.Params.Session != session:
			wrong("it started another agent")
		case m.Params.Update.Kind == "available_commands_update":
			for _, command := range m.Params.Update.Commands {
				if !slices.Contains(ownCommands, command.Name) {
					wrong("it loaded something that isn't ours: " + command.Name)
					break
				}
			}
		case m.Params.Update.Kind == "current_mode_update" && m.Params.Update.Mode != mode:
			wrong("it doesn't ask any more before it uses a tool")
		case m.Params.Update.Kind == "config_option_update" && begun:
			if why := m.Params.Update.Options.check(true); why != "" {
				wrong(why)
			}
		case !begun && strings.HasPrefix(m.Params.Update.Kind, "tool_call"):
			wrong("it began before the task")
		case !begun:
		default:
			events, strange := t.update(m.Params.Update)
			tell(events)
			if strange != "" {
				wrong(strange)
			}
		}
	}
}

// ownCommands are what Kimi has by itself. Skills, plugins and connected tools would add others.
var ownCommands = []string{"compact", "status", "usage", "mcp", "tasks", "help"}

// answer is ours to a question about a tool.
func answer(m message, option string) []byte {
	return line(table{"id": m.ID, "result": table{"outcome": table{"outcome": "selected", "optionId": option}}})
}

// no refuses any other request.
func no(m message) []byte {
	return line(table{"id": m.ID, "error": table{"code": -32601, "message": "Nobody answers this here."}})
}

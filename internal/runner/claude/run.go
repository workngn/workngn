package claude

import (
	"bufio"
	"encoding/json"
	"io"

	"workbench/internal/models"
	"workbench/internal/runner/relay"
	"workbench/internal/runner/tool"
)

// language is how we talk to Claude Code.
type language struct {
	job   work
	relay *relay.Relay // nil without an area of ours, because then Claude Code asks Anthropic itself
}

func (language) Task(text string) []byte { return line(ticket(text)) }

func (language) Message(id, text string) []byte {
	message := ticket(text)
	message["uuid"] = id // it repeats this one when it has the message
	return line(message)
}

func line(message map[string]any) []byte {
	text, _ := json.Marshal(message) // only texts, so it never fails
	return append(text, '\n')
}

// ticket is the message with the task. Texts in it come from other people, so they must stay texts:
// otherwise Claude Code itself would replace "@/some/file" with the file, and run "/something".
func ticket(task string) map[string]any {
	return map[string]any{
		"type":               "user",
		"message":            map[string]any{"role": "user", "content": task},
		"parent_tool_use_id": nil,
		"client_composed":    true,
	}
}

const lookedOutside = "it looked outside of the project's files"

// Read follows the messages until the program closes its output.
func (l language) Read(from io.Reader, to *tool.Working) (seen tool.Seen) {
	t := translator{job: l.job, hide: to.Hide, asked: map[string]block{}, left: map[string]bool{}}
	lines := bufio.NewReaderSize(from, 64<<10)
	var (
		start    *first
		last     *result
		subtype  string
		apiError string   // the last kind of error from Anthropic
		cost     float64  // of the whole session
		held     []string // messages that it repeated after a result. They count once it works again
		skipped  int
	)
	good := false
	var settle func(*tool.Seen, bool)
	if l.relay != nil {
		settle = l.follow(to)
	}
	defer func() {
		if start != nil {
			seen.Version, seen.Model = start.Version, start.Model
		}
		if last != nil {
			seen.Ended, seen.Result, seen.Turns = true, last.Result, last.Turns
		}
		seen.Did, seen.Why = t.did, why(subtype, apiError)
		if !good && apiError == "model_not_found" {
			name := l.job.Model
			if name == "" {
				name = seen.Model
			}
			if name != "" {
				seen.Own = tool.Claude.MissingModel(name)
			}
		}
		// Claude Code counts the earlier runs of a session too. If we don't know what they cost, they count
		// again, so that a day never costs more than we think.
		if seen.Cost, seen.Spent = cost, cost; l.job.GoesOn && l.job.Spent >= 0 && cost >= l.job.Spent {
			seen.Cost -= l.job.Spent
		}
		if last != nil {
			if seen.Used = last.tokens(); seen.Used != nil {
				before := &tool.Tokens{}
				if l.job.GoesOn {
					before = l.job.Used
				}
				seen.Tokens = seen.Used.Since(before)
			}
		}
		if settle != nil {
			settle(&seen, good)
		}
	}()
	wrong := func(why string) {
		seen.Wrong = why
		to.Wrong()
	}
	for {
		line, tooLong, err := tool.ReadLine(lines)
		if err != nil {
			return seen
		}
		var m message
		if seen.Wrong != "" || len(line) == 0 && !tooLong {
			continue
		}
		if tooLong || json.Unmarshal(line, &m) != nil {
			if m.Type == "system" && m.Subtype == "init" {
				wrong("we can't read what it loaded")
				continue
			}
			if skipped++; skipped == 1 {
				to.Tell(tool.Event{Kind: tool.Note, Text: "Claude Code wrote something that we can't read. It isn't shown here."})
			}
			continue
		}
		switch {
		case m.Type == "system" && m.Subtype == "init":
			if ours := l.job.Workspace; l.job.inOurArea() && ours != nil && ours.Shut != nil {
				ours.Shut() // before the first command, because it could reach them as well as Claude Code
			}
			if why := m.first.check(l.job); why != "" {
				wrong(why)
				continue
			}
			start = &m.first
			if l.job.Workspace != nil && !m.workspace(l.job) {
				to.Tell(tool.Event{Kind: tool.Note, Text: "The tools for the workspace didn't start. The agent works without them."})
			}
		case m.Type == "user" && m.Replay: // our own words, and never the agent's
			if !to.Heard(m.UUID) {
				continue // the task
			}
			if last != nil {
				held = append(held, m.UUID)
				continue
			}
			to.Tell(tool.Event{Kind: tool.Heard, Text: m.UUID})
		case start == nil && (m.Type == "assistant" || m.Type == "user" || m.Type == "result" && m.good()):
			wrong("it began before it said what it loaded")
		case m.Type == "assistant":
			if last != nil && to.AnotherTurn() {
				// How the last turn ended says nothing about this one.
				last, seen.Asked, subtype, apiError, seen.How = nil, nil, "", "", tool.Unknown
				for _, id := range held {
					to.Tell(tool.Event{Kind: tool.Heard, Text: id})
				}
				held = nil
			}
			if m.Error != "" {
				apiError = m.Error
			}
			if m.Message.Model != "<synthetic>" {
				seen.Worked = true
				if !models.Is(l.job.Model, m.Message.Model) {
					wrong(otherModel(l.job, m.Message.Model))
					continue
				}
			}
			events, strange := t.fromAgent(m)
			for _, e := range events {
				if e.Kind == tool.Said {
					seen.Message = e.Text
				}
				to.Tell(e)
			}
			if strange != "" {
				wrong("it used the tool " + tool.Short(strange))
			} else if t.once > 1 {
				wrong("it started a command again that was allowed once")
			} else if t.other {
				// Claude Code's own rule is wider than one command. It lets "x && x" and "NODE_ENV=production x" through.
				wrong("it started something else than the one command that was allowed")
			}
		case m.Type == "user":
			for _, e := range t.fromTools(m) {
				to.Tell(e)
			}
			if t.gotOutside(m) { // its answer may repeat what it saw
				wrong(lookedOutside)
			}
		case m.Type == "result":
			last, subtype = &m.result, m.Subtype
			now, known := m.cost()
			cost, seen.How = max(cost, now), tool.Unknown
			if known {
				seen.How = tool.Reported
			}
			if seen.Asked = nil; m.good() {
				if e := t.text(tool.Said, m.Result); e.Text != "" {
					seen.Message = e.Text
				}
				_, seen.Asked = tool.TakeQuestion(m.Result, l.job.Word)
			}
			good = m.good()
			to.Result(good)
			if len(t.left) > 0 { // nobody said that it was refused
				wrong(lookedOutside)
			}
		case m.isQuiet():
		default:
			to.Tell(tool.Claude.UnknownEvent())
		}
	}
}

// why translates the reasons that Claude Code itself names.
func why(subtype, apiError string) tool.Reason {
	switch {
	case subtype == "error_max_budget_usd":
		return tool.CostLimit
	case apiError == "authentication_failed" || apiError == "oauth_org_not_allowed":
		return tool.SignedOut
	case apiError == "rate_limit" || apiError == "billing_error":
		return tool.UsageLimit
	}
	return ""
}

// good says if a run ended well. A result can call itself a success although it failed, so both signs must
// be good.
func (m message) good() bool { return m.IsError != nil && !*m.IsError && m.Subtype == "success" }

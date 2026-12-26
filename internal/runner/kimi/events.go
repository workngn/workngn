package kimi

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"workbench/internal/runner/tool"
)

// update is one thing that the agent does or says, or a question about it.
type update struct {
	Kind     string          `json:"sessionUpdate"`
	Message  string          `json:"messageId"`
	Content  json.RawMessage `json:"content"` // one part of a text, or a list for a tool
	ID       string          `json:"toolCallId"`
	Title    string          `json:"title"` // in a question, the name of the tool. Otherwise words for people
	Status   string          `json:"status"`
	Input    map[string]any  `json:"rawInput"`
	Mode     string          `json:"currentModeId"`
	Options  options         `json:"configOptions"`
	Commands []struct {
		Name string `json:"name"`
	} `json:"availableCommands"`
}

// choice is one possible answer to a question.
type choice struct {
	ID string `json:"optionId"`
}

type part struct {
	Type    string `json:"type"`
	Content struct {
		Text string `json:"text"`
	} `json:"content"`
	Path string `json:"path"`
	Old  string `json:"oldText"`
	New  string `json:"newText"`
}

// parts are what a tool's result has in it.
func (u update) parts() (all []part) {
	json.Unmarshal(u.Content, &all)
	return all
}

// text puts the texts of a tool's result together.
func (u update) text() string {
	var all []string
	for _, one := range u.parts() {
		if one.Content.Text != "" {
			all = append(all, strings.TrimSuffix(one.Content.Text, "\n"))
		}
	}
	return strings.Join(all, "\n")
}

// lines counts how many lines a change adds and removes. What is the same before and after it doesn't count.
func (p part) lines() (added, removed int) {
	split := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	before, after := split(p.Old), split(p.New)
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	return len(after), len(before)
}

// call is one use of a tool that Kimi asked about.
type call struct {
	name     string
	input    map[string]any
	accepted bool
}

func (c call) text(name string) string {
	text, _ := c.input[name].(string)
	return text
}

func (c call) path() string {
	if path := c.text("path"); path != "" {
		return path
	}
	return c.text("file_path")
}

// The ID of a call begins with the number of the turn. For another agent, its name comes before that.
var ownCall = regexp.MustCompile(`^\d+:`)

const mostSaid = 2 << 20 // bytes of one text. Its end counts, because a question is there

// translator turns updates into events, and answers Kimi's questions.
type translator struct {
	job   work
	hide  *tool.Hider
	did   tool.Did
	asked *tool.Question // in the agent's last words

	calls map[string]call // those that work now, by their ID
	once  bool            // the only command of the job has started

	saying  string // the message that comes in now, in parts
	message []byte
}

func (t *translator) show(kind tool.Kind, text string) tool.Event {
	return t.hide.Event(kind, text, t.job.Word)
}

// said returns the message that came in, now that it's complete.
func (t *translator) said() (events []tool.Event) {
	if text := string(t.message); strings.TrimSpace(text) != "" {
		_, t.asked = tool.TakeQuestion(text, t.job.Word)
		if e := t.show(tool.Said, text); e.Text != "" || t.asked != nil {
			events = append(events, e)
		}
	}
	t.saying, t.message = "", nil
	return events
}

// asks answers a question about one use of a tool. strange says what the agent shouldn't have at all.
func (t *translator) asks(u update, offered []choice) (yes bool, events []tool.Event, strange string) {
	events = t.said()
	now := call{name: u.Title, input: u.Input}
	switch {
	case !ownCall.MatchString(u.ID):
		return false, events, "it started another agent"
	case !slices.Contains(ourTools, now.name):
		return false, events, "it has the tool " + tool.Short(now.name)
	case !slices.ContainsFunc(offered, func(one choice) bool { return one.ID == "approve_once" }):
		return false, events, "it asks in a way that we don't know"
	}
	now.accepted = t.job.allows(now.name, now.input) && !(now.name == "Bash" && t.once)
	t.calls[u.ID] = now
	command := now.text("command")
	switch {
	case !now.accepted:
		refused := tool.Event{Kind: tool.Refused, Text: strings.ToLower(now.name), File: t.hide.File(t.job.Copy, now.path())}
		if now.name == "Bash" {
			refused = tool.Event{Kind: tool.Refused, Text: t.show(tool.Ran, command).Text}
		}
		events = append(events, refused)
	case now.name == "Bash":
		t.once = t.job.Once != ""
		events = append(events, t.show(tool.Ran, command))
	}
	return now.accepted, events, ""
}

// update translates one update. strange says what the agent shouldn't have done.
func (t *translator) update(u update) (events []tool.Event, strange string) {
	switch u.Kind {
	case "agent_message_chunk":
		var part struct {
			Text string `json:"text"`
		}
		json.Unmarshal(u.Content, &part)
		if u.Message != t.saying {
			events = t.said()
			t.saying = u.Message
		}
		if t.message = append(t.message, part.Text...); len(t.message) > 2*mostSaid {
			t.message = slices.Clone(t.message[len(t.message)-mostSaid:])
		}
		return events, ""
	case "notice":
		if title := t.show(tool.Said, u.Title).Text; title != "" {
			events = append(t.said(), tool.Event{Kind: tool.Note, Text: "Kimi: " + title})
		}
		return events, ""
	case "tool_call", "tool_call_update":
		events = t.said()
		if !ownCall.MatchString(u.ID) {
			return events, "it started another agent"
		}
		if u.Status != "completed" && u.Status != "failed" {
			return events, "" // it still works, or waits for our answer
		}
		now, known := t.calls[u.ID]
		delete(t.calls, u.ID) // some models use an ID again
		switch {
		case u.Status == "completed" && !now.accepted:
			return events, "it used a tool without a yes"
		case known && !now.accepted: // we have already said that it was refused
			return events, ""
		case !known: // a model can ask for a tool that doesn't exist, and that does nothing
			return append(events, tool.Event{Kind: tool.Refused, Text: "a tool that isn't there, or a wrong use of one"}), ""
		}
		return append(events, t.ended(u, now)...), ""
	}
	return nil, "" // thoughts, plans, titles, the use of tokens, and what doesn't do anything
}

// ended says how one use of a tool went that we had accepted.
func (t *translator) ended(u update, now call) (events []tool.Event) {
	failed, file := u.Status == "failed", t.hide.File(t.job.Copy, now.path())
	switch now.name {
	case "Bash":
		e := t.show(tool.Output, u.text())
		e.Failed = failed
		t.did.Count(tool.Short(t.show(tool.Ran, now.text("command")).Text), failed)
		return append(events, e)
	case "Write", "Edit":
		if failed {
			return append(events, tool.Event{Kind: tool.Output, Text: "The file couldn't be changed.", File: file, Failed: true})
		}
		changed := tool.Event{Kind: tool.Changed, File: file}
		for _, one := range u.parts() {
			if one.Type == "diff" {
				changed.Added, changed.Removed = one.lines()
				break
			}
		}
		t.did.ChangedAfter = t.did.Ran > 0
		return append(events, changed)
	}
	if failed {
		return append(events, tool.Event{Kind: tool.Output, Text: t.show(tool.Output, u.text()).Text, Failed: true})
	}
	what := tool.Event{Kind: tool.Read, File: file}
	if now.name != "Read" {
		what.Text = tool.Short(t.hide.Clean(strings.ToLower(now.name) + " " + now.text("pattern")))
	}
	return append(events, what)
}

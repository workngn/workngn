package opencode

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"workbench/internal/runner/tool"
)

// update is one thing that the agent does or says.
type update struct {
	Kind     string                     `json:"sessionUpdate"`
	Message  string                     `json:"messageId"`
	Content  json.RawMessage            `json:"content"` // one part of a text, or a list for a tool
	ID       string                     `json:"toolCallId"`
	Name     string                     `json:"name"` // only in the first message about a tool
	Status   string                     `json:"status"`
	Input    map[string]any             `json:"rawInput"`
	Meta     map[string]json.RawMessage `json:"_meta"`
	Commands []struct {
		Name string `json:"name"`
	} `json:"availableCommands"`
	Output struct {
		Error    string `json:"error"`
		Metadata struct {
			Exit   *int   `json:"exit"`
			Status string `json:"status"`
			Files  []struct {
				File    string `json:"file"`
				Added   int    `json:"additions"`
				Removed int    `json:"deletions"`
			} `json:"files"`
		} `json:"metadata"`
	} `json:"rawOutput"`
}

func (u update) input(name string) string {
	text, _ := u.Input[name].(string)
	return text
}

// text puts the texts of a tool's result together.
func (u update) text() string {
	var parts []struct {
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	json.Unmarshal(u.Content, &parts)
	var all []string
	for _, part := range parts {
		if part.Content.Text != "" {
			all = append(all, strings.TrimSuffix(part.Content.Text, "\n"))
		}
	}
	return strings.Join(all, "\n")
}

// ourTools are the ones that our rules allow, at least for some files or commands.
var ourTools = []string{"shell", "read", "edit", "write", "patch", "glob", "grep"}

const mostSaid = 2 << 20 // bytes of one text. Its end counts, because a question is there

// translator turns updates into events.
type translator struct {
	job   work
	hide  *tool.Hider
	did   tool.Did
	asked *tool.Question // in the agent's last words

	names  map[string]string         // the tools that work now, by the ID of their call
	begun  map[string]string         // the commands of them that started
	inputs map[string]map[string]any // what they got
	once   int                       // how often the only command of the job started

	saying  string // the message that comes in now, in parts
	message []byte
}

func (t *translator) show(kind tool.Kind, text string) tool.Event {
	return t.hide.Event(kind, text, t.job.Word)
}

// file names a file from the copy on, so that no one sees the rest of the computer.
func (t *translator) file(path string) string {
	if name, err := filepath.Rel(t.job.Copy, path); err == nil && filepath.IsLocal(name) {
		path = name
	}
	return tool.Short(t.hide.Clean(path))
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
	case "tool_call", "tool_call_update":
		events = t.said()
		if u.Name != "" {
			t.names[u.ID] = strings.ToLower(u.Name)
		}
		if len(u.Input) > 0 {
			t.inputs[u.ID] = u.Input
		}
		u.Input = t.inputs[u.ID] // the last message about a tool doesn't have it
		more, strange := t.tool(u, t.names[u.ID])
		if u.Status == "completed" || u.Status == "failed" {
			delete(t.names, u.ID) // some models use an ID again
			delete(t.begun, u.ID)
			delete(t.inputs, u.ID)
		}
		return append(events, more...), strange
	}
	return nil, "" // thoughts, titles, the use of tokens, and what doesn't do anything
}

func (t *translator) tool(u update, name string) (events []tool.Event, strange string) {
	done, failed := u.Status == "completed", u.Status == "failed"
	if !slices.Contains(ourTools, name) {
		if done {
			return nil, "it used " + tool.Short(name)
		}
		if failed { // a model can ask for a tool that is closed or doesn't exist, and that does nothing
			events = append(events, tool.Event{Kind: tool.Refused, Text: tool.Short(name)})
		}
		return events, ""
	}
	refused := failed && refusal(u.Output.Error)
	switch name {
	case "shell":
		command := u.input("command")
		if u.Status == "in_progress" && t.begun[u.ID] == "" && command != "" { // it repeats this while the command runs
			t.begun[u.ID] = command
			if t.job.Once != "" && strings.TrimSpace(command) == t.job.Once {
				if t.once++; t.once > 1 {
					return nil, "it started a command again that was allowed once"
				}
			}
			events = append(events, t.show(tool.Ran, command))
		}
		if t.job.Once != "" && done && strings.TrimSpace(t.begun[u.ID]) != t.job.Once { // such as "export X=y && " before it
			return events, "it ran another command than the one that was allowed"
		}
		switch exit := u.Output.Metadata.Exit; {
		case refused:
			events = append(events, tool.Event{Kind: tool.Refused, Text: t.show(tool.Ran, command).Text})
		case done || failed:
			e := t.show(tool.Output, u.text())
			e.Failed = failed || exit == nil && u.Output.Metadata.Status != "running" || exit != nil && *exit != 0
			if exit != nil { // otherwise it was stopped, or still runs in the background
				t.did.Count(tool.Short(t.show(tool.Ran, command).Text), e.Failed)
			}
			events = append(events, e)
		}
	case "edit", "write", "patch":
		path := u.input("path")
		switch files := u.Output.Metadata.Files; {
		case done && t.job.Once != "":
			return events, "it changed a file, and only one command was allowed"
		case refused:
			events = append(events, tool.Event{Kind: tool.Refused, Text: "change", File: t.file(path)})
		case failed:
			events = append(events, tool.Event{Kind: tool.Output, Text: "The file couldn't be changed.", File: t.file(path), Failed: true})
		case done:
			for _, file := range files {
				events = append(events, tool.Event{Kind: tool.Changed, File: t.file(file.File), Added: file.Added, Removed: file.Removed})
			}
			if len(files) == 0 {
				events = append(events, tool.Event{Kind: tool.Changed, File: t.file(path)})
			}
			t.did.ChangedAfter = t.did.Ran > 0
		}
	default:
		what := tool.Event{Kind: tool.Read, File: t.file(u.input("path"))}
		if name != "read" {
			what.Text = tool.Short(t.hide.Clean(name + " " + u.input("pattern")))
		}
		switch {
		case refused:
			what.Kind = tool.Refused
			events = append(events, what)
		case failed:
			events = append(events, tool.Event{Kind: tool.Output, Text: t.show(tool.Output, u.Output.Error).Text, Failed: true})
		case done:
			events = append(events, what)
		}
	}
	return events, ""
}

// refusal says if a rule was the reason, and not a mistake.
func refusal(text string) bool {
	for _, begin := range []string{"Permission denied: ", "Blocked by configuration policy", "Portable shell scanner cannot analyze"} {
		if strings.HasPrefix(text, begin) {
			return true
		}
	}
	return false
}

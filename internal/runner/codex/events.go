package codex

import (
	"path/filepath"
	"regexp"
	"strings"

	"workbench/internal/runner/tool"
)

// item is one thing that the agent does or says.
type item struct {
	Type     string `json:"type"`
	ClientID string `json:"clientId"`
	Text     string `json:"text"`
	Command  string `json:"command"`
	Status   string `json:"status"`
	Output   string `json:"aggregatedOutput"`
	Code     *int   `json:"exitCode"`
	Path     string `json:"path"`
	Actions  []struct {
		Type string `json:"type"`
		Path string `json:"path"`
	} `json:"commandActions"`
	Changes []struct {
		Path string `json:"path"`
		Kind struct {
			Type string `json:"type"`
		} `json:"kind"`
		Diff string `json:"diff"`
	} `json:"changes"`
}

// translator turns items into events.
type translator struct {
	job   work
	hide  *tool.Hider
	did   tool.Did
	asked *tool.Question // in the agent's last words
}

func (t *translator) text(kind tool.Kind, text string) tool.Event {
	return t.hide.Event(kind, text, t.job.Word)
}

// file names a file from the copy on, so that no one sees the rest of the computer.
func (t *translator) file(path string) string {
	if name, err := filepath.Rel(t.job.Copy, path); err == nil && filepath.IsLocal(name) {
		path = name
	}
	return tool.Short(t.hide.Clean(path))
}

var inShell = regexp.MustCompile(`(?s)^(?:/[\w/]*/)?(?:ba|z)?sh -l?c '([^']*)'$`)

// item translates one item when it starts, and again when it's done. strange is the name of a kind that the
// agent shouldn't have.
func (t *translator) item(i item, done bool) (events []tool.Event, strange string) {
	command := i.Command
	if found := inShell.FindStringSubmatch(command); found != nil {
		command = found[1]
	}
	switch i.Type {
	case "agentMessage":
		if done {
			_, t.asked = tool.TakeQuestion(i.Text, t.job.Word)
			if e := t.text(tool.Said, i.Text); e.Text != "" || t.asked != nil {
				events = append(events, e)
			}
		}
	case "commandExecution":
		reads := len(i.Actions) > 0
		for _, action := range i.Actions {
			reads = reads && action.Type != "unknown"
		}
		switch {
		case !done && !reads:
			events = append(events, t.text(tool.Ran, command))
		case !done:
		case i.Status == "declined":
			events = append(events, tool.Event{Kind: tool.Refused, Text: t.text(tool.Ran, command).Text})
		default:
			failed := i.Status != "completed" || i.Code == nil || *i.Code != 0
			if reads && !failed {
				for _, action := range i.Actions {
					if action.Type == "read" {
						events = append(events, tool.Event{Kind: tool.Read, File: t.file(action.Path)})
					} else {
						events = append(events, tool.Event{Kind: tool.Read, Text: t.text(tool.Ran, command).Text})
					}
				}
				return events, ""
			}
			e := t.text(tool.Output, i.Output)
			e.Failed = failed
			if !reads {
				t.did.Count(tool.Short(t.text(tool.Ran, command).Text), failed)
			}
			events = append(events, e)
		}
	case "fileChange":
		for _, change := range i.Changes {
			e := tool.Event{Kind: tool.Changed, File: t.file(change.Path)}
			switch {
			case !done:
				continue
			case i.Status == "declined":
				e.Kind, e.Text = tool.Refused, "change"
			case i.Status != "completed":
				e.Kind, e.Text, e.Failed = tool.Output, "The file couldn't be changed.", true
			default:
				e.Added, e.Removed = countLines(change.Kind.Type, change.Diff)
				t.did.ChangedAfter = t.did.Ran > 0
			}
			events = append(events, e)
		}
	case "imageView":
		if done {
			events = append(events, tool.Event{Kind: tool.Read, File: t.file(i.Path)})
		}
	case "userMessage": // our own words, and never the agent's
		if done && i.ClientID != "" {
			events = append(events, tool.Event{Kind: tool.Heard, Text: i.ClientID})
		}
	case "reasoning", "plan", "contextCompaction":
	default: // websites, other tools, helpers of the agent, and what we don't know
		return nil, i.Type
	}
	return events, ""
}

// countLines reads a diff. For a new or a deleted file, Codex sends its text alone.
func countLines(kind, diff string) (added, removed int) {
	if diff == "" {
		return 0, 0
	}
	if kind != "update" {
		n := strings.Count(strings.TrimSuffix(diff, "\n"), "\n") + 1
		if kind == "delete" {
			return 0, n
		}
		return n, 0
	}
	for line := range strings.Lines(diff) {
		switch {
		case strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- "):
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

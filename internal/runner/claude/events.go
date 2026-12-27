package claude

import (
	"encoding/json"
	"math"
	"slices"
	"strings"

	"workbench/internal/models"
	"workbench/internal/runner/tool"
)

// message is one line from Claude Code, with the parts that we use.
type message struct {
	Type           string          `json:"type"`
	Subtype        string          `json:"subtype"`
	Error          string          `json:"error"`
	UUID           string          `json:"uuid"`
	Replay         bool            `json:"isReplay"` // one of our own messages, which Claude Code repeats when it has it
	Message        spoken          `json:"message"`
	ToolUseResult  json.RawMessage `json:"tool_use_result"`
	ToolResultMeta []struct {
		ID                string `json:"id"`
		NonExecutionKind  string `json:"non_execution_kind"`
		PermissionDecided struct {
			Decision string `json:"decision"`
		} `json:"permission_decision"`
	} `json:"tool_result_meta"`

	first  // for system/init
	result // for result
}

// spoken is what the agent or a tool said.
type spoken struct {
	Model   string
	Content json.RawMessage
}

// UnmarshalJSON also takes a text, as in Claude Code's own line about a refusal. We leave it out, because the tool's
// answer says the same.
func (s *spoken) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		return nil
	}
	var all struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	}
	err := json.Unmarshal(data, &all)
	s.Model, s.Content = all.Model, all.Content
	return err
}

type first struct {
	SessionID             string   `json:"session_id"`
	Tools                 []string `json:"tools"`
	Folder                string   `json:"cwd"`
	Mode                  string   `json:"permissionMode"`
	Version               string   `json:"claude_code_version"`
	Model                 string   `json:"model"`
	Sandbox               *bool    `json:"sandbox_enabled"`
	APIKeySource          string   `json:"apiKeySource"`
	AdditionalDirectories []string `json:"additional_directories"`
	Servers               []struct {
		Name string `json:"name"`
	} `json:"mcp_servers"`
	Skills  []any `json:"skills"`
	Plugins []struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		Source string `json:"source"`
	} `json:"plugins"`
}

type result struct {
	IsError *bool           `json:"is_error"`
	Result  string          `json:"result"`
	Cost    json.RawMessage `json:"total_cost_usd"`
	Turns   int             `json:"num_turns"`
	Models  map[string]struct {
		New    int64 `json:"inputTokens"` // neither kept nor known
		Kept   int64 `json:"cacheCreationInputTokens"`
		Known  int64 `json:"cacheReadInputTokens"`
		Output int64 `json:"outputTokens"`
	} `json:"modelUsage"`
}

type block struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
	IsError   bool   `json:"is_error"`
	Input     struct {
		Command     string `json:"command"`
		FilePath    string `json:"file_path"`
		Path        string `json:"path"`    // of Glob and Grep, where to look
		Pattern     string `json:"pattern"` // and what for
		Unsandboxed bool   `json:"dangerouslyDisableSandbox"`
	} `json:"input"`
	Content json.RawMessage `json:"content"`
}

// blocks reads the parts of a message. A text alone counts as one part.
func blocks(raw json.RawMessage) []block {
	var all []block
	if json.Unmarshal(raw, &all) == nil {
		return all
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && text != "" {
		return []block{{Type: "text", Text: text}}
	}
	return nil
}

// otherModel is for a run that asked for one. Claude Code may take another one by itself, for example if the
// account can't use it.
func otherModel(job work, used string) string {
	return "it uses the model " + tool.Short(used) + " instead of " + tool.Short(job.Model)
}

// check compares Claude Code's first message with what we asked for. Whatever is different could
// give the agent more than the owner allowed.
func (m first) check(job work) string {
	tools := job.tools()
	if m.workspace(job) {
		tools = append(tools, job.ours()...)
	}
	same := len(m.Tools) == len(tools)
	for _, name := range tools {
		same = same && contains(m.Tools, name)
	}
	for _, plugin := range m.Plugins {
		if plugin.Path != "builtin" || !strings.HasSuffix(plugin.Source, "@builtin") {
			return "it loaded the plugin " + tool.Short(plugin.Name)
		}
	}
	switch {
	case tool.Older(m.Version, OldestVersion):
		return "its version is " + tool.Short(m.Version) + ", and we need " + OldestVersion + " or newer"
	case !same:
		return "its tools are " + tool.Short(strings.Join(m.Tools, ", "))
	case len(m.Servers) > 1 || len(m.Servers) == 1 && (job.Workspace == nil || m.Servers[0].Name != job.Workspace.Name):
		return "it connected to other tools"
	case len(m.Skills) > 0:
		return "it loaded skills"
	case m.Folder != job.Copy:
		return "it works in another folder"
	case slices.ContainsFunc(m.AdditionalDirectories, func(folder string) bool { return !slices.Contains(job.more(), folder) }):
		return "it opened more folders"
	case m.Mode != mode && (m.Mode != forced || !scrubbed()):
		return "its mode is " + tool.Short(m.Mode)
	case m.Sandbox == nil: // the documentation doesn't name this field, but without it we don't know
		return "it doesn't say if its sandbox is on"
	case !*m.Sandbox && !job.inOurArea():
		return "its sandbox is off"
	case *m.Sandbox && job.inOurArea(): // macOS refuses a second one, so none of its commands would work
		return "its sandbox is on, and it can't be on inside of ours"
	case !models.Is(job.Model, m.Model):
		return otherModel(job, m.Model)
	case m.SessionID != job.Session:
		return "it has another session"
	case job.APIKey == nil && m.APIKeySource != "none":
		return "it would use an API key that you didn't choose"
	case job.APIKey != nil && m.APIKeySource != "ANTHROPIC_API_KEY":
		return "it doesn't use the API key that you chose"
	}
	return ""
}

// workspace says if the agent has our own tools. It can work without them, so it's no mistake if they are
// missing. But some of them, or others, are one.
func (m first) workspace(job work) bool {
	return len(m.Servers) == 1 && slices.ContainsFunc(job.ours(), func(name string) bool { return contains(m.Tools, name) })
}

func contains(all []string, one string) bool {
	for _, s := range all {
		if s == one {
			return true
		}
	}
	return false
}

// translator turns messages into events. It remembers what each tool was asked, because the answer
// comes later and names only a number.
type translator struct {
	job   work
	hide  *tool.Hider
	asked map[string]block
	left  map[string]bool // what an agent that only reads asked for outside of the copy, until it's refused
	did   tool.Did
	once  int  // how often it started the only command of the job
	other bool // it started something else instead
}

func (t *translator) text(kind tool.Kind, text string) tool.Event {
	return t.hide.Event(kind, text, t.job.Word)
}

// fromAgent translates what the agent said and what it wants to do. strange is the name of a tool
// that it shouldn't have.
func (t *translator) fromAgent(m message) (events []tool.Event, strange string) {
	for _, b := range blocks(m.Message.Content) {
		switch {
		case b.Type == "text":
			if e := t.text(tool.Said, b.Text); e.Text != "" {
				events = append(events, e)
			}
		case b.Type == "tool_use" && !contains(t.job.tools(), b.Name) && !contains(t.job.ours(), b.Name):
			return events, b.Name
		case b.Type == "tool_use":
			t.asked[b.ID] = b
			if t.job.OnlyReads && b.outside(t.job.Copy) {
				t.left[b.ID] = true
			}
			if b.Name == "Bash" {
				if t.job.Once != "" && strings.TrimSpace(b.Input.Command) == t.job.Once {
					t.once++
				} else if t.job.Once != "" {
					t.other = true
				}
				events = append(events, t.text(tool.Ran, b.Input.Command))
				if b.Input.Unsandboxed {
					events = append(events, tool.Event{Kind: tool.Note, Text: "The agent asked to run this outside the sandbox. That is switched off."})
				}
			}
		}
	}
	return events, ""
}

// fromTools translates what became of it.
func (t *translator) fromTools(m message) (events []tool.Event) {
	for _, b := range blocks(m.Message.Content) {
		asked, ok := t.asked[b.ToolUseID]
		if b.Type != "tool_result" || !ok {
			continue
		}
		delete(t.asked, b.ToolUseID)
		var text strings.Builder
		for _, part := range blocks(b.Content) {
			text.WriteString(part.Text)
		}
		file := t.hide.File(t.job.Copy, asked.Input.FilePath+asked.Input.Path) // no tool has both
		switch {
		case refused(m, b.ToolUseID):
			delete(t.left, b.ToolUseID)
			e := tool.Event{Kind: tool.Refused, Text: t.text(tool.Ran, asked.Input.Command).Text}
			if asked.Name != "Bash" {
				e.Text, e.File = strings.ToLower(asked.Name), file
			}
			events = append(events, e)
		case contains(t.job.ours(), asked.Name): // the page lists what our server was asked. The answer stays out of the log
		case asked.Name == "Bash" || b.IsError:
			e := t.text(tool.Output, text.String())
			e.Failed = b.IsError
			if asked.Name == "Bash" {
				t.did.Count(tool.Short(t.text(tool.Ran, asked.Input.Command).Text), b.IsError)
			} else {
				e.File = file
			}
			events = append(events, e)
		case asked.Name == "Read":
			events = append(events, tool.Event{Kind: tool.Read, File: file})
		case asked.Name == "Glob" || asked.Name == "Grep":
			events = append(events, tool.Event{Kind: tool.Read, Text: tool.Short(t.hide.Clean(asked.Input.Pattern))})
		default:
			e := tool.Event{Kind: tool.Changed, File: file}
			e.Added, e.Removed = countLines(m.ToolUseResult)
			t.did.ChangedAfter = t.did.Ran > 0
			events = append(events, e)
		}
	}
	return events
}

// gotOutside says if a tool that looked outside of the copy got an answer. Call it after fromTools.
func (t *translator) gotOutside(m message) bool {
	return slices.ContainsFunc(blocks(m.Message.Content), func(b block) bool { return b.Type == "tool_result" && t.left[b.ToolUseID] })
}

// refused says if a rule stopped a tool. A tool that was interrupted isn't refused.
func refused(m message, id string) bool {
	for _, meta := range m.ToolResultMeta {
		if meta.ID == id {
			return meta.NonExecutionKind == "permission-rule" || meta.PermissionDecided.Decision == "reject"
		}
	}
	return false
}

func countLines(raw json.RawMessage) (added, removed int) {
	var change struct {
		Type    string `json:"type"`
		Content string `json:"content"`
		Patch   []struct {
			Lines []string `json:"lines"`
		} `json:"structuredPatch"`
	}
	json.Unmarshal(raw, &change) // without it, the event has no numbers
	for _, part := range change.Patch {
		for _, line := range part.Lines {
			switch {
			case strings.HasPrefix(line, "+"):
				added++
			case strings.HasPrefix(line, "-"):
				removed++
			}
		}
	}
	if change.Type == "create" && added == 0 && change.Content != "" {
		added = strings.Count(strings.TrimSuffix(change.Content, "\n"), "\n") + 1
	}
	return added, removed
}

// tokens adds up all models, because helpers of the agent can use another one. Like the cost, it's of the whole
// session. Its field "usage" isn't: that is only the last turn, without helpers.
func (r result) tokens() *tool.Tokens {
	if len(r.Models) == 0 {
		return nil
	}
	var all tool.Tokens
	for _, one := range r.Models {
		if min(one.New, one.Kept, one.Known, one.Output) < 0 {
			return nil
		}
		all.Add(tool.Tokens{Input: one.New + one.Kept + one.Known, Cached: one.Known, Output: one.Output})
	}
	return &all
}

// cost reads the estimate. It isn't known if it's missing, not a number, or less than nothing.
func (r result) cost() (cost float64, known bool) {
	if len(r.Cost) == 0 || string(r.Cost) == "null" || json.Unmarshal(r.Cost, &cost) != nil || cost < 0 || math.IsInf(cost, 0) || math.IsNaN(cost) {
		return 0, false
	}
	return cost, true
}

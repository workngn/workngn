// Package mcp reads what a tool says about itself and its answers, in the words of the Model Context Protocol. A
// tool is a stranger, so nothing here trusts it. The server uses it for connected tools, and the runner for
// programs on its computer.
package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"workbench/internal/visible"
)

const (
	MostActions     = 200      // of one tool
	MostDescription = 8_000    // characters
	MostCallFields  = 64 << 10 // bytes that an agent can send in one call
	MostAnswer      = 40_000   // characters that it gets back
	mostFields      = 32 << 10 // bytes, for the fields of one action
	mostShown       = 100      // fields that people see. More than that, and the action is left out
)

// Level says what an agent may do with an action.
type Level string

const (
	Allowed       Level = "allowed"
	NeedsApproval Level = "approval" // where everything starts
	Blocked       Level = "blocked"
)

// Action is something that a tool can do. The words are the tool's own.
type Action struct {
	Name        string
	Description string
	Fields      []Field
	Print       string // the version of it that an owner looks at
	Level       Level
	Changed     bool // the tool changed it since an owner chose the level

	Definition json.RawMessage // what it takes, as a JSON schema
}

// Schema is what the action takes, as JSON.
func (a Action) Schema() string { return string(a.Definition) }

// Field is something that an action takes.
type Field struct {
	Name, Kind, Description string
	Required                bool
}

// RawAction is how a tool describes one. Its own word that it "only reads" is left out, because anyone can say so.
type RawAction struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Schema      any    `json:"inputSchema"`
}

var goodAction = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// GoodName says if an action can have this name.
func GoodName(name string) bool { return goodAction.MatchString(name) }

// Clean returns the actions that agents could use, sorted by name, and how many can't be used. What people
// see is exactly what an agent will get, so hidden characters are written out.
func Clean(all []RawAction) (good []Action, leftOut int) {
	names := map[string]int{}
	for _, one := range all {
		names[strings.ToLower(one.Name)]++
	}
	for _, one := range all {
		action, ok := cleanOne(one)
		// With two of the same name, nobody knows which one a yes is for.
		if !ok || names[strings.ToLower(one.Name)] > 1 || len(good) == MostActions {
			leftOut++
			continue
		}
		good = append(good, action)
	}
	slices.SortFunc(good, func(a, b Action) int { return strings.Compare(a.Name, b.Name) })
	return good, leftOut
}

func cleanOne(raw RawAction) (Action, bool) {
	action := Action{Name: raw.Name, Description: Written(raw.Description), Level: NeedsApproval}
	if action.Description == "" {
		action.Description = Written(raw.Title)
	}
	schema, isObject := cleanWords(raw.Schema).(map[string]any)
	if !goodAction.MatchString(raw.Name) || !isObject || schema["type"] != "object" || utf8.RuneCountInString(action.Description) > MostDescription {
		return Action{}, false
	}
	if _, ok := HeadersIn(schema); !ok {
		return Action{}, false
	}
	text, err := ToJSON(schema)
	if err != nil || len(text) > mostFields || !plain(schema) {
		return Action{}, false
	}
	action.Definition = text
	if action.Fields = FieldsOf(text); len(action.Fields) > mostShown {
		return Action{}, false
	}
	print, err := ToJSON([]any{action.Name, action.Description, action.Definition})
	if err != nil {
		return Action{}, false
	}
	sum := sha256.Sum256(print)
	action.Print = hex.EncodeToString(sum[:])
	return action, true
}

// Written keeps the lines of a text, and writes out what nobody could see.
func Written(text string) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = visible.Written(line)
	}
	return strings.Join(lines, "\n")
}

// cleanWords does the same with the descriptions of fields, however deep they are.
func cleanWords(value any) any {
	switch value := value.(type) {
	case []any:
		for i := range value {
			value[i] = cleanWords(value[i])
		}
	case map[string]any:
		for name, inner := range value {
			if text, isText := inner.(string); isText && (name == "description" || name == "title") {
				value[name] = Written(text)
			} else {
				value[name] = cleanWords(inner)
			}
		}
	}
	return value
}

// plain says whether people can see everything in the rest of the fields, such as their names.
func plain(value any) bool {
	switch value := value.(type) {
	case string:
		return Written(value) == strings.TrimSpace(value)
	case []any:
		return !slices.ContainsFunc(value, func(inner any) bool { return !plain(inner) })
	case map[string]any:
		for name, inner := range value {
			if visible.Written(name) != name || !plain(inner) {
				return false
			}
		}
	}
	return true
}

// ToJSON always writes the same value in the same way, and leaves signs such as < as they are.
func ToJSON(value any) (json.RawMessage, error) {
	var text bytes.Buffer
	to := json.NewEncoder(&text)
	to.SetEscapeHTML(false)
	err := to.Encode(value)
	return bytes.TrimSpace(text.Bytes()), err
}

// FieldsOf returns the fields of an action, the required ones first.
func FieldsOf(schema json.RawMessage) []Field {
	var form struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	_ = json.Unmarshal(schema, &form) // without fields that we understand, there are none to show
	fields := []Field{}
	for name, text := range form.Properties {
		field := Field{Name: name, Required: slices.Contains(form.Required, name)}
		var about struct {
			Type        any    `json:"type"`
			Description string `json:"description"`
		}
		_ = json.Unmarshal(text, &about)
		field.Kind, _ = about.Type.(string)
		field.Description = about.Description
		fields = append(fields, field)
	}
	slices.SortFunc(fields, func(a, b Field) int {
		if a.Required != b.Required {
			if a.Required {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return fields
}

// More is the whole definition, if the fields don't show all of it, such as words deep inside. Otherwise it's
// empty. An owner must be able to see everything that an agent will read.
func (a Action) More() string {
	var form map[string]json.RawMessage
	if json.Unmarshal(a.Definition, &form) != nil {
		return string(a.Definition)
	}
	var properties map[string]map[string]any
	odd := form["properties"] != nil && json.Unmarshal(form["properties"], &properties) != nil
	for name := range form {
		odd = odd || !slices.Contains([]string{"type", "properties", "required", "additionalProperties", "$schema"}, name)
	}
	for _, field := range properties {
		for name, value := range field {
			_, isText := value.(string)
			odd = odd || !isText || name != "type" && name != "description"
		}
	}
	var text bytes.Buffer
	if !odd || json.Indent(&text, a.Definition, "", "  ") != nil {
		return ""
	}
	return text.String()
}

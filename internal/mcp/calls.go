package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"workbench/internal/buildinfo"
	"workbench/internal/known"
)

// Newest is the version of the protocol without a greeting. See https://modelcontextprotocol.io/specification
const Newest = "2026-07-28"

// Older are the versions that want a greeting first. The first one is the one that we ask for.
var Older = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// Codes of errors.
const (
	Unsupported = -32022 // only the newest version has it
	NoMethod    = -32601
)

// Message is an answer.
type Message struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"` // each kind of error has another one
	} `json:"error"`
}

// Us is how we introduce ourselves.
func Us() map[string]any { return map[string]any{"name": "Workngn", "version": buildinfo.Version} }

// Meta is what each request of the newest version says about itself.
func Meta() map[string]any {
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion":    Newest,
		"io.modelcontextprotocol/clientInfo":         Us(),
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
}

// CleanFields returns the fields of a call exactly as they will be sent and shown. Reading them first makes
// sure that both are the same: with a name twice, a tool could take another one than people see.
func CleanFields(text string) (string, bool) {
	from := json.NewDecoder(strings.NewReader(text))
	from.UseNumber()
	var fields map[string]any
	if from.Decode(&fields) != nil || fields == nil {
		return "", false
	}
	if _, err := from.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	clean, err := ToJSON(fields)
	return string(clean), err == nil && len(clean) <= MostCallFields
}

// Read turns the result of a call into a text. ok is what the tool says about it, and clear is false if we
// can't read it.
func Read(hide *known.Known, result json.RawMessage) (text string, ok, clear bool) {
	var got struct {
		Type    string `json:"resultType"`
		Content []struct {
			Type, Text, URI, Name string
			Resource              struct{ Text, URI string }
		} `json:"content"`
		Data  any  `json:"structuredContent"`
		Error bool `json:"isError"`
	}
	from := json.NewDecoder(bytes.NewReader(result))
	from.UseNumber()
	if result == nil || from.Decode(&got) != nil || got.Type != "" && got.Type != "complete" {
		return "", false, false
	}
	var parts []string
	for _, one := range got.Content {
		switch {
		case one.Type == "text":
			parts = append(parts, one.Text)
		case one.Type == "resource" && one.Resource.Text != "":
			parts = append(parts, one.Resource.Text)
		case one.Type == "resource_link":
			parts = append(parts, strings.TrimSpace(one.Name+" "+one.URI))
		default:
			parts = append(parts, "[Something that isn't text, and can't be shown here]")
		}
	}
	if len(parts) == 0 && got.Data != nil {
		// Each text by itself, because as JSON a line break inside the key would hide it.
		if data, err := ToJSON(hideIn(hide, got.Data)); err == nil {
			parts = append(parts, string(data))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "The tool said nothing more.")
	}
	return ForAgent(hide, strings.Join(parts, "\n\n")), !got.Error, true
}

func hideIn(hide *known.Known, value any) any {
	switch value := value.(type) {
	case string:
		return hide.Hide(value)
	case json.Number:
		if text := hide.Hide(value.String()); text != value.String() {
			return text
		}
	case []any:
		for i := range value {
			value[i] = hideIn(hide, value[i])
		}
	case map[string]any:
		clean := make(map[string]any, len(value))
		for name, inner := range value {
			clean[hide.Hide(name)] = hideIn(hide, inner)
		}
		return clean
	}
	return value
}

// ForAgent hides the key first, so that cutting can't leave a part of it.
func ForAgent(hide *known.Known, text string) string {
	text = hide.Hide(Written(hide.Hide(strings.ToValidUTF8(text, ""))))
	if utf8.RuneCountInString(text) > MostAnswer {
		text = string([]rune(text)[:MostAnswer]) + "\n[The rest is missing, because it was too long. Ask for less.]"
	}
	return text
}

// A tool can want some fields also as headers. In the newest version, it may refuse a call without them.
const headerMark = "x-mcp-header"

var goodToken = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,100}$")

// Wanted is a field that also goes into a header.
type Wanted struct {
	Path []string
	Name string
}

// HeadersIn finds them. ok is false if one is where it mustn't be. Then nobody may use the action.
func HeadersIn(schema any) (list []Wanted, ok bool) {
	names := map[string]bool{}
	ok = true
	var look func(value any, path []string, reachable bool)
	look = func(value any, path []string, reachable bool) {
		switch value := value.(type) {
		case []any:
			for _, inner := range value {
				look(inner, nil, false)
			}
		case map[string]any:
			if mark, has := value[headerMark]; has {
				name, _ := mark.(string)
				kind, _ := value["type"].(string)
				if !reachable || len(path) == 0 || !goodToken.MatchString(name) || names[strings.ToLower(name)] || !slices.Contains([]string{"string", "integer", "boolean"}, kind) {
					ok = false
					return
				}
				names[strings.ToLower(name)] = true
				list = append(list, Wanted{path, name})
			}
			for word, inner := range value {
				fields, isObject := inner.(map[string]any)
				if word != "properties" || !isObject {
					look(inner, nil, false)
					continue
				}
				for field, one := range fields { // the names here are the tool's own, so none of them is a mark
					look(one, append(slices.Clone(path), field), reachable)
				}
			}
		}
	}
	look(schema, nil, true)
	return list, ok
}

package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// An AI service can load addresses that stand in a request, and run tools of its own. Both would be a way out
// past the websites that are closed, with whatever the agent can read in the address. So messages and tools are
// written anew: only texts, embedded pictures, and tools that the coding tool runs itself.

var (
	errPicture = errors.New("a picture must be part of the request, not an address")
	// Not all companies say what a picture costs at most. Our settings for the coding tools don't offer pictures either.
	errPaidPicture = errors.New("nobody can say before what a picture will cost with this AI service, so it could pass the cost limit. Describe to the agent what is on it")
	errTooLong     = errors.New("the conversation is too long. Start the agent again with a smaller task")
	errContent     = errors.New("a message can only have texts and pictures")
	errTool        = errors.New("only tools of the type function are allowed, not the AI service's own")
	errShape       = errors.New("this isn't a request that we know")
)

// exact reads JSON and keeps long numbers as they are.
func exact(from json.RawMessage, to any) error {
	reader := json.NewDecoder(bytes.NewReader(from))
	reader.UseNumber()
	return reader.Decode(to)
}

// only keeps the texts with these names.
func only(from table, names ...string) table {
	kept := table{}
	for _, name := range names {
		if text, ok := from[name].(string); ok {
			kept[name] = text
		}
	}
	return kept
}

func messages(from json.RawMessage) ([]table, error) {
	var all []table
	if exact(from, &all) != nil {
		return nil, errShape
	}
	kept := make([]table, 0, len(all))
	for _, one := range all {
		// Some services want back what the model thought, under one of the last two names.
		message := only(one, "role", "content", "name", "tool_call_id", "refusal", "reasoning_content", "reasoning")
		switch content := one["content"].(type) {
		case string:
		case nil:
			message["content"] = nil
		case []any:
			parts := make([]table, 0, len(content))
			for _, one := range content {
				part, err := part(one)
				if err != nil {
					return nil, err
				}
				parts = append(parts, part)
			}
			message["content"] = parts
		default:
			return nil, errContent
		}
		if one["tool_calls"] != nil {
			calls, ok := one["tool_calls"].([]any)
			if !ok {
				return nil, errShape
			}
			kept := make([]table, 0, len(calls))
			for _, one := range calls {
				call, err := call(one)
				if err != nil {
					return nil, err
				}
				kept = append(kept, call)
			}
			message["tool_calls"] = kept
		}
		kept = append(kept, message)
	}
	return kept, nil
}

func hasPicture(messages any) bool {
	all, _ := messages.([]table)
	for _, message := range all {
		parts, _ := message["content"].([]table)
		if slices.ContainsFunc(parts, func(part table) bool { return part["type"] == "image_url" }) {
			return true
		}
	}
	return false
}

func part(of any) (table, error) {
	one, _ := of.(table)
	switch one["type"] {
	case "text", "refusal":
		return only(one, "type", "text", "refusal"), nil
	case "image_url":
		picture, _ := one["image_url"].(table)
		if address, _ := picture["url"].(string); !strings.HasPrefix(address, "data:image/") {
			return nil, errPicture
		}
		return table{"type": "image_url", "image_url": only(picture, "url", "detail")}, nil
	}
	return nil, errContent
}

// call is a tool that the model used earlier.
func call(of any) (table, error) {
	one, _ := of.(table)
	function, ok := one["function"].(table)
	if !ok || one["type"] != nil && one["type"] != "function" {
		return nil, errTool
	}
	kept := only(one, "id")
	kept["type"], kept["function"] = "function", only(function, "name", "arguments")
	// Google refuses to go on without this mark of its own.
	extra, _ := one["extra_content"].(table)
	if google, _ := extra["google"].(table); google["thought_signature"] != nil {
		kept["extra_content"] = table{"google": only(google, "thought_signature")}
	}
	return kept, nil
}

func tools(from json.RawMessage) ([]table, error) {
	var all []table
	if exact(from, &all) != nil {
		return nil, errShape
	}
	kept := make([]table, 0, len(all))
	for _, one := range all {
		function, ok := one["function"].(table)
		if !ok || one["type"] != "function" {
			return nil, errTool
		}
		kept = append(kept, table{"type": "function", "function": function})
	}
	return kept, nil
}

// choice is which tool the model must use: a word, or one function.
func choice(from json.RawMessage) (any, error) {
	var one any
	if exact(from, &one) != nil {
		return nil, errShape
	}
	switch one := one.(type) {
	case string, nil:
		return one, nil
	case table:
		if function, ok := one["function"].(table); ok && one["type"] == "function" {
			return table{"type": "function", "function": only(function, "name")}, nil
		}
	}
	return nil, errTool
}

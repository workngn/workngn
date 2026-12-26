package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"workbench/internal/models"
	"workbench/internal/prices"
	"workbench/internal/runner/tool"
)

// claude is the format of Anthropic. It checks that a conversation comes back exactly as it was, so messages and
// tools aren't written anew here, as they are for the others. What we don't know is refused.
type claude struct{}

const claudePath = "/v1/messages"

// LongestMessage is in tokens. Claude Code asks for so much by itself, and what the model thinks counts too.
const LongestMessage = 32_000

// ForClaude is the service for Claude Code. model is what was asked for, also one of the short names, or empty for
// Claude Code's own choice. Each request has the price of its own model.
func ForClaude(address, model string) (Service, error) {
	if !models.Good("claude", model) {
		return Service{}, errors.New("Claude Code has no such model")
	}
	return Service{Address: strings.TrimRight(address, "/"), Model: model, Company: prices.Anthropic}, nil
}

func (claude) word(from http.Header) string { return from.Get("X-Api-Key") }

func (claude) here(at *url.URL) bool {
	return at.Path == claudePath && (at.RawQuery == "" || at.RawQuery == "beta=true")
}

var (
	versionDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	// What may be switched on. Each of them costs nothing extra, and none lets Anthropic open an address or run a tool.
	extras = regexp.MustCompile(`^(claude-code|interleaved-thinking|effort|context-1m|context-management|prompt-caching(-scope)?|extended-cache-ttl|fine-grained-tool-streaming|structured-outputs)-\d{4}-?\d{2}-?\d{2}$`)
)

func (claude) ask(to Service, came, goes *http.Request, key string) {
	goes.URL.Path += "/messages"
	goes.URL.RawQuery = came.URL.RawQuery
	goes.Header.Set("X-Api-Key", key)
	version := came.Header.Get("Anthropic-Version")
	if !versionDay.MatchString(version) {
		version = "2023-06-01"
	}
	goes.Header.Set("Anthropic-Version", version)
	var wanted []string
	for _, line := range came.Header.Values("Anthropic-Beta") {
		for one := range strings.SplitSeq(line, ",") {
			if one = strings.TrimSpace(one); extras.MatchString(one) {
				wanted = append(wanted, one)
			} else if one != "" {
				to.tell("left out the extra %s", tool.Short(one))
			}
		}
	}
	if len(wanted) > 0 {
		goes.Header.Set("Anthropic-Beta", strings.Join(wanted, ","))
	}
}

// claudeFields go on as they are. Left out are above all the ones that cost more (speed, inference_geo), ask another
// model (fallbacks), or give Anthropic tools and places of its own (mcp_servers, container).
var claudeFields = []string{"messages", "system", "tools", "tool_choice", "temperature", "top_p", "top_k", "stop_sequences",
	"thinking", "output_config", "metadata", "cache_control"}

func (claude) request(to Service, body []byte) (Service, []byte, error) {
	// Of two fields with the same name, we could look at one and Anthropic at the other.
	if err := onlyOnce(body); err != nil {
		return to, nil, err
	}
	var asked map[string]json.RawMessage
	if err := json.Unmarshal(body, &asked); err != nil {
		return to, nil, errShape
	}
	var model string
	var stream bool
	json.Unmarshal(asked["model"], &model)
	json.Unmarshal(asked["stream"], &stream)
	if !stream {
		return to, nil, errors.New("an answer in one piece")
	}
	// Claude Code gives small work of its own to a Haiku, whatever model the agent has.
	if !models.Is(to.Model, model) && !models.Is("haiku", model) {
		return to, nil, errors.New("another model")
	}
	price, known := prices.Listed(prices.Anthropic, model, time.Now())
	if !known {
		return to, nil, fmt.Errorf("nobody knows what the model %s costs, so its limit would be empty", tool.Short(model))
	}
	to.Model, to.Price = model, price

	var files files
	for name, check := range map[string]func(any) error{
		"messages": func(all any) error { return claudeMessages(all, &files) }, "system": claudeSystem, "tools": claudeTools, "tool_choice": claudeChoice,
	} {
		var value any
		if asked[name] != nil && exact(asked[name], &value) != nil {
			return to, nil, errShape
		}
		if err := check(value); err != nil {
			return to, nil, err
		}
	}
	var most int64
	if json.Unmarshal(asked["max_tokens"], &most) != nil || most < 1 {
		return to, nil, errors.New("this isn't a number of tokens")
	}
	send := map[string]any{"model": model, "stream": true, "max_tokens": min(most, LongestMessage), "service_tier": "standard_only"}
	if most > LongestMessage {
		to.tell("made the longest answer shorter: %d tokens instead of %d", LongestMessage, most)
	}
	for name := range asked {
		if _, ours := send[name]; !ours && !slices.Contains(claudeFields, name) {
			to.tell("left out the field %s", tool.Short(name))
		}
	}
	if files.pictures > 0 {
		to.tell("pictures in a request: %d, together %d bytes", files.pictures, files.length/4*3)
	}
	to.Pictures = price.PicturesAtMost(model, files.pictures)
	length := -files.length
	for _, name := range claudeFields {
		if value, ok := asked[name]; ok {
			send[name] = value
			length += len(value)
		}
	}
	if length > mostText {
		return to, nil, errTooLong
	}
	body, err := json.Marshal(send)
	return to, body, err
}

// onlyOnce refuses JSON in which one object has the same name twice.
func onlyOnce(body []byte) error {
	reader := json.NewDecoder(bytes.NewReader(body))
	reader.UseNumber()
	type level struct {
		names map[string]bool // nil in a list
		value bool            // the next text is a value, and not a name
	}
	var levels []level
	for {
		token, err := reader.Token()
		if err == io.EOF && len(levels) == 0 {
			return nil
		}
		if err != nil {
			return errShape
		}
		if end, ok := token.(json.Delim); ok && (end == '}' || end == ']') {
			levels = levels[:len(levels)-1]
			continue
		}
		if len(levels) > 0 {
			if now := &levels[len(levels)-1]; now.names != nil {
				if name, ok := token.(string); ok && !now.value {
					if now.names[name] {
						return errors.New("the same field twice")
					}
					now.names[name], now.value = true, true
					continue
				}
				now.value = false
			}
		}
		if begin, ok := token.(json.Delim); ok {
			next := level{}
			if begin == '{' {
				next.names = map[string]bool{}
			}
			levels = append(levels, next)
		}
	}
}

// has refuses every field that isn't one of these.
func has(one table, names ...string) error {
	for name := range one {
		if !slices.Contains(names, name) {
			return fmt.Errorf("the field %s, which we don't know", tool.Short(name))
		}
	}
	return nil
}

// files are the pictures of one request.
type files struct{ pictures, length int }

func claudeMessages(all any, files *files) error {
	messages, ok := all.([]any)
	if !ok {
		return errShape
	}
	for _, one := range messages {
		message, _ := one.(table)
		if err := has(message, "role", "content"); err != nil {
			return err
		}
		role, _ := message["role"].(string)
		if !slices.Contains([]string{"user", "assistant", "system"}, role) {
			return errShape
		}
		if err := claudeContent(message["content"], files, claudeParts); err != nil {
			return err
		}
	}
	return nil
}

func claudeSystem(system any) error {
	if system == nil {
		return nil
	}
	return claudeContent(system, new(files), []string{"text"})
}

// claudeParts is what a message can have, and claudeResults what a tool can give back.
var (
	claudeParts   = []string{"text", "image", "document", "thinking", "redacted_thinking", "tool_use", "tool_result"}
	claudeResults = []string{"text", "image", "document"}
)

func claudeContent(content any, files *files, types []string) error {
	if _, ok := content.(string); ok {
		return nil
	}
	parts, ok := content.([]any)
	if !ok {
		return errContent
	}
	for _, one := range parts {
		part, _ := one.(table)
		kind, _ := part["type"].(string)
		if !slices.Contains(types, kind) {
			return errContent
		}
		var err error
		switch kind {
		case "text":
			// A quote names where it's from. Only Anthropic's own search and marked files make them, and nothing here can ask for either.
			if quotes, _ := part["citations"].([]any); part["citations"] != nil && (quotes == nil || len(quotes) > 0) {
				return errContent
			}
			err = has(part, "type", "text", "cache_control", "citations")
		case "image", "document":
			if err = claudeFile(kind, part["source"], files); err == nil {
				err = has(part, "type", "source", "cache_control", "title", "context")
			}
		case "thinking":
			err = has(part, "type", "thinking", "signature")
		case "redacted_thinking":
			err = has(part, "type", "data")
		case "tool_use":
			if err = claudeCaller(part["caller"]); err == nil {
				err = has(part, "type", "id", "name", "input", "cache_control", "caller")
			}
		case "tool_result":
			if part["content"] != nil {
				err = claudeContent(part["content"], files, claudeResults)
			}
			if err == nil {
				err = has(part, "type", "tool_use_id", "content", "is_error", "cache_control")
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

var (
	errPDF         = errors.New("nobody can say before what a PDF will cost, so it could pass the cost limit. Give the agent the text of the PDF, or pictures of its pages")
	errPictureKind = errors.New("a picture must be a PNG, JPEG, GIF or WebP")
	claudePictures = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
)

// claudeFile is a picture, or a document that is only text. It must be part of the request. A picture has a highest
// price, so we count it. A PDF has none: Anthropic reads its text too, and that can be of any length.
func claudeFile(kind string, from any, files *files) error {
	source, _ := from.(table)
	data, ok := source["data"].(string)
	if way := source["type"]; !ok || way != "base64" && (way != "text" || kind == "image") {
		return errPicture
	}
	if source["type"] == "base64" {
		if kind != "image" {
			return errPDF
		}
		if media, _ := source["media_type"].(string); !slices.Contains(claudePictures, media) {
			return errPictureKind
		}
		files.pictures++
		files.length += len(data)
	}
	return has(source, "type", "media_type", "data")
}

// claudeCaller says who used a tool. A program that runs at Anthropic could too.
func claudeCaller(caller any) error {
	if caller == nil {
		return nil
	}
	if one, _ := caller.(table); one["type"] != "direct" || len(one) != 1 {
		return errTool
	}
	return nil
}

var errClaudeTool = errors.New("only the coding tool's own tools are allowed, not Anthropic's")

func claudeTools(all any) error {
	if all == nil {
		return nil
	}
	tools, ok := all.([]any)
	if !ok {
		return errShape
	}
	for _, one := range tools {
		tool, _ := one.(table)
		if kind := tool["type"]; tool == nil || kind != nil && kind != "custom" {
			return errClaudeTool
		}
		if callers := tool["allowed_callers"]; callers != nil {
			if list, _ := callers.([]any); len(list) != 1 || list[0] != "direct" {
				return errClaudeTool
			}
		}
		if err := has(tool, "type", "name", "description", "input_schema", "cache_control", "strict", "eager_input_streaming",
			"input_examples", "defer_loading", "allowed_callers"); err != nil {
			return err
		}
	}
	return nil
}

func claudeChoice(choice any) error {
	if choice == nil {
		return nil
	}
	one, _ := choice.(table)
	if kind, _ := one["type"].(string); !slices.Contains([]string{"auto", "any", "tool", "none"}, kind) {
		return errClaudeTool
	}
	return has(one, "type", "name", "disable_parallel_tool_use")
}

// no lets the text through when the request itself was wrong, because Claude Code reads there what to change, for
// example that the conversation is too long. In all other cases, only the word goes on.
func (claude) no(status int, body io.Reader, key string) (code, message string) {
	text, _ := io.ReadAll(io.LimitReader(body, 64<<10))
	code = codeOf(bytes.NewReader(text))
	var said struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(text, &said)
	if message = said.Error.Message; status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge ||
		message == "" || len(message) > 2000 || showsPart(message, key) {
		message = saidNo(code)
	}
	return code, message
}

// showsPart says if a text has a piece of the key in it. Eight letters are enough.
func showsPart(text, key string) bool {
	const piece = 8
	for at := 0; at+piece <= len(key); at++ {
		if strings.Contains(text, key[at:at+piece]) {
			return true
		}
	}
	return strings.Contains(text, "sk-ant")
}

func (claude) refusal(code, message string) any {
	return table{"type": "error", "error": table{"type": code, "message": message}}
}

func (claude) count() counter { return &claudeCount{} }

type claudeCount struct {
	used      prices.Kept
	in, out   bool // it said how much it read, and how much it wrote
	stopped   bool // it came to its end, so the last numbers are the right ones
	different bool // the price could be another one
}

// claudeUsage is what an answer used so far. Later numbers replace earlier ones.
type claudeUsage struct {
	New    *int64 `json:"input_tokens"`
	Kept   *int64 `json:"cache_creation_input_tokens"`
	Known  *int64 `json:"cache_read_input_tokens"`
	Output *int64 `json:"output_tokens"`
	Parts  *struct {
		Long int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
	Tools map[string]any `json:"server_tool_use"`
	Speed string         `json:"speed"`
	Tier  string         `json:"service_tier"`
	Place string         `json:"inference_geo"`
}

func (c *claudeCount) piece(data []byte) (ended bool) {
	var piece struct {
		Type    string `json:"type"`
		Message struct {
			Usage *claudeUsage `json:"usage"`
		} `json:"message"`
		Usage *claudeUsage `json:"usage"`
	}
	if json.Unmarshal(data, &piece) != nil {
		return false
	}
	switch piece.Type {
	case "message_start":
		c.add(piece.Message.Usage)
	case "message_delta":
		if piece.Usage != nil && piece.Usage.Output != nil {
			c.out = true
		}
		c.add(piece.Usage)
	case "message_stop":
		c.stopped = true
		return true
	}
	return false
}

func (c *claudeCount) add(u *claudeUsage) {
	if u == nil {
		return
	}
	kept := c.used.Short + c.used.Long
	for to, from := range map[*int64]*int64{&c.used.New: u.New, &c.used.Known: u.Known, &c.used.Output: u.Output, &kept: u.Kept} {
		if from != nil {
			*to = *from
		}
	}
	if u.Parts != nil {
		c.used.Long = u.Parts.Long
	}
	c.used.Short = kept - c.used.Long
	c.in = c.in || u.New != nil
	for _, times := range u.Tools {
		c.different = c.different || times != 0.0
	}
	c.different = c.different || u.Speed == "fast" || u.Tier == "priority" || u.Place == "us"
}

func (c *claudeCount) tokens() tool.Tokens {
	return tool.Tokens{Input: c.used.Input(), Cached: c.used.Known, Output: c.used.Output}
}

func (c *claudeCount) cost(to Service) (*prices.Money, bool) {
	u := c.used
	if !c.in || !c.out || !c.stopped || min(u.New, u.Short, u.Long, u.Known, u.Output) < 0 || max(u.New, u.Short, u.Long, u.Known, u.Output) > mostTokens || u.Input() < 1 {
		return nil, false
	}
	cost := to.Price.CostKept(to.Model, u)
	return &cost, !c.different
}

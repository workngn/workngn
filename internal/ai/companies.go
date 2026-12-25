package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"workbench/internal/prices"
	"workbench/internal/secrets"
)

// Company is who runs a service.
type Company = prices.Company

const (
	Anthropic          = prices.Anthropic
	OpenAI             = prices.OpenAI
	Google             = prices.Google
	Compatible Company = "compatible" // any service that speaks OpenAI's format, at its own address
)

// realBases is where the companies answer.
var realBases = map[Company]string{
	Anthropic: "https://api.anthropic.com",
	OpenAI:    "https://api.openai.com/v1",
	Google:    "https://generativelanguage.googleapis.com",
}

// Name is what people call a service. One with its own address is called by that, with the path:
// at some hosts, each path belongs to someone else.
func Name(company Company, address string) string {
	switch company {
	case Anthropic:
		return "Anthropic"
	case OpenAI:
		return "OpenAI"
	case Google:
		return "Google"
	}
	if parsed, err := url.Parse(address); err == nil && parsed.Host != "" {
		return parsed.Host + parsed.Path
	}
	return "The service"
}

// The test asks for one word. The limit leaves room for models that think before they answer.
const (
	testQuestion = "Reply with the word OK."
	testLength   = 1000 // tokens
	mostModels   = 1000
)

// modelName keeps a service from putting any text it likes on our page.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,199}$`)

// How many letters and digits of a key may not turn up in something that people see. Real names
// and sentences share fewer with a real key. A sentence is longer, so it needs a longer piece.
const (
	secretPiece = 6
	answerPiece = 12
)

// repeatsKey returns whether a text shares a piece of the key, whatever its capitals and signs
// are. Of a short key, it must be the whole. A key of less than 4 letters protects nothing.
// A bad service can still hide the key in ways that we don't notice. It has the key anyway, and
// only owners see the names.
func repeatsKey(key secrets.Text, piece int) func(text string) bool {
	secret := plain(key.Reveal())
	size := min(piece, len(secret))
	if size < 4 {
		return func(string) bool { return false }
	}
	pieces := map[string]bool{}
	for i := range len(secret) - size + 1 {
		pieces[secret[i:i+size]] = true
	}
	return func(name string) bool {
		name = plain(name)
		for i := range len(name) - size + 1 {
			if pieces[name[i:i+size]] {
				return true
			}
		}
		return false
	}
}

// plain keeps the letters and digits, in small letters.
func plain(text string) string {
	return strings.Map(func(letter rune) rune {
		if (letter >= 'a' && letter <= 'z') || (letter >= '0' && letter <= '9') {
			return letter
		}
		return -1
	}, strings.ToLower(text))
}

// connected is a service with everything needed to ask it.
type connected struct {
	company Company
	base    string
	key     secrets.Text
}

// header holds the key. It never goes into an address, because addresses end up in logs.
func (s connected) header() http.Header {
	header := http.Header{}
	key := s.key.Reveal()
	switch {
	case s.company == Anthropic:
		header.Set("X-Api-Key", key)
		header.Set("Anthropic-Version", "2023-06-01")
	case s.company == Google:
		header.Set("X-Goog-Api-Key", key)
	case key != "":
		header.Set("Authorization", "Bearer "+key)
	}
	return header
}

// modelList holds the names of models. It reads one after another, because a bad service can send a
// million empty ones, and they would take a hundred times more memory than the answer.
type modelList []string

func (l *modelList) UnmarshalJSON(text []byte) error {
	entries := json.NewDecoder(bytes.NewReader(text))
	if start, err := entries.Token(); err != nil || start == nil { // null
		return err
	}
	for entries.More() && len(*l) < 5*mostModels {
		var model struct {
			ID      string   `json:"id"`
			Name    string   `json:"name"`                       // Google
			Methods []string `json:"supportedGenerationMethods"` // Google
		}
		if err := entries.Decode(&model); err != nil {
			return err
		}
		if slices.Contains(model.Methods, "generateContent") { // the others don't write text
			model.ID = strings.TrimPrefix(model.Name, "models/")
		}
		if model.ID != "" {
			*l = append(*l, model.ID)
		}
	}
	return nil
}

// models returns the names of the models that this key may use, in order.
func (c client) models(ctx context.Context, service connected) ([]string, Problem) {
	address := service.base + "/models"
	switch service.company {
	case Anthropic:
		address = service.base + "/v1/models?limit=1000"
	case Google:
		address = service.base + "/v1beta/models?pageSize=1000"
	}
	answer, problem, _ := c.send(ctx, http.MethodGet, address, service.header(), nil, listLimit)
	if problem != Works {
		return nil, problem
	}
	var list struct {
		Data   modelList `json:"data"`
		Models modelList `json:"models"` // Google
	}
	if json.Unmarshal(answer, &list) != nil {
		return nil, Unclear
	}
	names := []string(list.Data)
	if service.company == Google {
		names = list.Models
	}
	repeats := repeatsKey(service.key, secretPiece)
	names = slices.DeleteFunc(names, func(name string) bool { return !modelName.MatchString(name) || repeats(name) })
	if len(names) == 0 {
		return nil, Unclear
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return names[:min(len(names), mostModels)], Works
}

// question returns where to ask a model for a short text, and the body to send. orders say what to
// do with the text. If they are empty, the text says it itself. longest is the
// highest number of tokens in the answer. It includes what the model thinks before it writes.
func (s connected) question(model, orders, text string, longest int64) (address string, body []byte, err error) {
	messages := []map[string]string{{"role": "user", "content": text}}
	if orders != "" && s.company != Anthropic {
		messages = append([]map[string]string{{"role": "system", "content": orders}}, messages...)
	}
	fields := map[string]any{"model": model, "messages": messages}
	address = s.base + "/chat/completions"
	switch s.company {
	case Anthropic:
		address = s.base + "/v1/messages"
		fields["max_tokens"] = longest
		if orders != "" {
			fields["system"] = orders
		}
	case OpenAI:
		fields["max_completion_tokens"] = longest
		fields["store"] = false
	case Google:
		address = s.base + "/v1/interactions"
		fields = map[string]any{
			"model": model, "input": text, "store": false,
			"generation_config": map[string]any{"max_output_tokens": longest},
		}
		if orders != "" {
			fields["system_instruction"] = orders
		}
	default:
		fields["max_tokens"] = longest // older services don't know the new name
	}
	body, err = json.Marshal(fields)
	return address, body, err
}

// highest returns the most tokens that a question can use. A token is at least one byte of text,
// and normal text has about four bytes for each. So this is several times too high.
func highest(company Company, body []byte, longest int64) tokens {
	used := tokens{Input: int64(len(body)), Output: longest}
	if company == OpenAI { // it can decide by itself to keep a long text for the next request
		used.Remembered = used.Input
	}
	return used
}

// spent is what a request really used, if we know.
type spent struct {
	known bool
	tokens
}

// test asks a model a question. What it answers doesn't matter, only that it does.
func (c client) test(ctx context.Context, service connected, address string, body []byte) (Problem, spent) {
	_, problem, used := c.ask(ctx, service, address, body)
	if problem == CutOff { // it did answer
		problem = Works
	}
	return problem, used
}

// ask sends a question to a model, and returns what it wrote. That can be empty. With CutOff, it is
// only the beginning, or nothing if the model was still thinking.
func (c client) ask(ctx context.Context, service connected, address string, body []byte) (string, Problem, spent) {
	answer, problem, free := c.send(ctx, http.MethodPost, address, service.header(), body, replyLimit)
	if free {
		return "", problem, spent{known: true}
	}
	if problem != Works {
		var reply struct {
			Usage json.RawMessage `json:"usage"`
		}
		if json.Unmarshal(answer, &reply) != nil {
			return "", problem, spent{}
		}
		return "", problem, usedTokens(service.company, reply.Usage)
	}
	var reply struct {
		Type    string            `json:"type"`        // Anthropic
		Stop    json.RawMessage   `json:"stop_reason"` // Anthropic
		Choices []json.RawMessage `json:"choices"`     // OpenAI and compatible ones
		Status  string            `json:"status"`      // Google
		Usage   json.RawMessage   `json:"usage"`
	}
	if json.Unmarshal(answer, &reply) != nil {
		return "", Unclear, spent{}
	}
	used := usedTokens(service.company, reply.Usage)
	understood, cutOff := len(reply.Choices) > 0, false
	if understood {
		var first struct {
			Finish string `json:"finish_reason"`
		}
		_ = json.Unmarshal(reply.Choices[0], &first) // what can't be read isn't cut off
		cutOff = first.Finish == "length"
	}
	switch service.company {
	case Anthropic:
		understood, cutOff = reply.Type == "message", string(reply.Stop) == `"max_tokens"`
	case Google:
		cutOff = reply.Status == "incomplete"
		understood = reply.Status == "completed" || cutOff
	}
	if !understood {
		return "", Unclear, used
	}
	if cutOff {
		problem = CutOff
	}
	return textOf(service.company, answer), problem, used
}

// mostTokens is more than any model can read or write at once. A higher number is nonsense.
const mostTokens = 100_000_000

// usedTokens reads what the company counted. If that makes no sense, we don't know it.
func usedTokens(company Company, usage []byte) spent {
	var said struct {
		AnthropicIn  *int64 `json:"input_tokens"`
		AnthropicOut *int64 `json:"output_tokens"`

		OpenAIIn  *int64 `json:"prompt_tokens"`
		OpenAIOut *int64 `json:"completion_tokens"` // with what the model thought
		Details   struct {
			Remembered int64 `json:"cache_write_tokens"`
		} `json:"prompt_tokens_details"`

		GoogleIn      *int64 `json:"total_input_tokens"`
		GoogleOut     *int64 `json:"total_output_tokens"`
		GoogleThought int64  `json:"total_thought_tokens"`
	}
	if json.Unmarshal(usage, &said) != nil {
		return spent{}
	}
	in, out, more, remembered := said.OpenAIIn, said.OpenAIOut, int64(0), said.Details.Remembered
	switch company {
	case Anthropic:
		in, out, remembered = said.AnthropicIn, said.AnthropicOut, 0
	case Google:
		in, out, more, remembered = said.GoogleIn, said.GoogleOut, said.GoogleThought, 0
	}
	if in == nil || out == nil || *in < 1 || *in > mostTokens || remembered < 0 || remembered > *in ||
		min(*out, more) < 0 || max(*out, more) > mostTokens {
		return spent{}
	}
	return spent{known: true, tokens: tokens{Input: *in, Output: *out + more, Remembered: remembered}}
}

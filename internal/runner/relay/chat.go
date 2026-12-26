package relay

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"workbench/internal/prices"
	"workbench/internal/runner/tool"
)

// chat is the format of OpenAI. For its messages and tools, see content.go.
type chat struct{}

const chatPath = "/v1/chat/completions"

func (chat) word(from http.Header) string {
	word, ok := strings.CutPrefix(from.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return word
}

func (chat) here(at *url.URL) bool { return at.Path == chatPath && at.RawQuery == "" }

func (chat) request(to Service, body []byte) (Service, []byte, error) {
	body, err := to.request(body)
	return to, body, err
}

func (chat) ask(_ Service, _, goes *http.Request, key string) {
	goes.URL.Path += "/chat/completions"
	if key != "" {
		goes.Header.Set("Authorization", "Bearer "+key)
	}
}

func (chat) no(_ int, body io.Reader, _ string) (code, message string) {
	code = codeOf(body)
	return code, saidNo(code)
}

func (chat) refusal(code, message string) any {
	return table{"error": table{"message": message, "type": "workbench", "code": code}}
}

func (chat) count() counter { return &chatCount{} }

type chatCount struct {
	used    prices.Tokens
	cached  int64 // the part of the input that the service still had
	counted bool
}

func (c *chatCount) piece(data []byte) (ended bool) {
	if string(data) == "[DONE]" {
		return true
	}
	if tokens, cached, ok := usage(data); ok {
		c.used, c.cached, c.counted = tokens, cached, true // some services count after each piece, and the last one holds
	}
	return false
}

func (c *chatCount) tokens() tool.Tokens {
	return tool.Tokens{Input: c.used.Input, Cached: c.cached, Output: c.used.Output}
}

func (c *chatCount) cost(to Service) (*prices.Money, bool) {
	if !c.counted {
		return nil, false
	}
	if to.Company == prices.Moonshot {
		c.used.Remembered = 0 // it keeps text for five minutes at the price of reading. Longer costs more, and nobody can ask for it here
	}
	cost := to.Price.Cost(c.used)
	return &cost, c.used.Input <= prices.LongestInput
}

// Only these reach the service. Others could cost more than our prices say, such as a faster answer or a
// search on the web, or choose something that nobody sees. For messages and tools, see content.go.
var fields = []string{"parallel_tool_calls", "temperature", "top_p",
	"frequency_penalty", "presence_penalty", "seed", "stop", "reasoning_effort", "verbosity", "response_format", "prompt_cache_key"}

// answerLimits are the two names for the longest answer.
var answerLimits = []string{"max_tokens", "max_completion_tokens"}

// textIn adds up the texts of a request, without the pictures.
func textIn(value any) (length int) {
	switch value := value.(type) {
	case string:
		return len(value)
	case json.RawMessage:
		return len(value)
	case []any:
		for _, one := range value {
			length += textIn(one)
		}
	case []table:
		for _, one := range value {
			length += textIn(one)
		}
	case map[string]any:
		for name, one := range value {
			if name != "image_url" {
				length += textIn(one)
			}
		}
	}
	return length
}

// request writes a request anew, with nothing but what we know.
func (s Service) request(body []byte) ([]byte, error) {
	var asked map[string]json.RawMessage
	if err := json.Unmarshal(body, &asked); err != nil {
		return nil, err
	}
	var model string
	var stream bool
	json.Unmarshal(asked["model"], &model)
	json.Unmarshal(asked["stream"], &stream)
	if model != s.Model || !stream {
		return nil, errors.New("another model, or an answer in one piece")
	}
	send := map[string]any{"model": s.Model, "stream": true, "stream_options": map[string]bool{"include_usage": true}}
	for _, name := range fields {
		if value, ok := asked[name]; ok {
			send[name] = value
		}
	}
	var err error
	if send["messages"], err = messages(asked["messages"]); err != nil {
		return nil, err
	}
	if asked["tools"] != nil {
		if send["tools"], err = tools(asked["tools"]); err != nil {
			return nil, err
		}
	}
	if asked["tool_choice"] != nil {
		if send["tool_choice"], err = choice(asked["tool_choice"]); err != nil {
			return nil, err
		}
	}
	if s.Free {
		for _, name := range answerLimits {
			if value, ok := asked[name]; ok {
				send[name] = value
			}
		}
		return json.Marshal(send)
	}
	// One request can pass the cost limit, so it can't be as long as it likes. Commands can ask too, not only the coding tool.
	if hasPicture(send["messages"]) {
		return nil, errPaidPicture
	}
	if textIn(send) > mostText {
		return nil, errTooLong
	}
	most := int64(LongestAnswer)
	for _, name := range answerLimits {
		if value, ok := asked[name]; ok {
			var wish int64
			if json.Unmarshal(value, &wish) != nil || wish < 1 {
				return nil, errors.New("this isn't a number of tokens")
			}
			most = min(most, wish)
		}
	}
	switch s.Company {
	case prices.OpenAI:
		send["service_tier"] = "default"     // the one that our prices are for
		send["max_completion_tokens"] = most // its newer models refuse the other name
	case prices.Moonshot:
		send["max_completion_tokens"] = most
	default:
		send["max_tokens"] = most
	}
	return json.Marshal(send)
}

const mostTokens = 100_000_000 // more than any model can read or write at once

// usage finds the number of tokens in a piece of the answer. Most pieces have none.
func usage(data []byte) (used prices.Tokens, cached int64, ok bool) {
	var piece struct {
		Usage *struct {
			In      *int64 `json:"prompt_tokens"`
			Out     *int64 `json:"completion_tokens"`
			All     int64  `json:"total_tokens"`
			Cached  int64  `json:"cached_tokens"` // Moonshot has it here
			Details struct {
				Cached     int64 `json:"cached_tokens"`
				Remembered int64 `json:"cache_write_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &piece) != nil || piece.Usage == nil || piece.Usage.In == nil || piece.Usage.Out == nil {
		return prices.Tokens{}, 0, false
	}
	u := piece.Usage
	// Some services leave what the model thought out of its answer, and have it only in the total.
	used = prices.Tokens{Input: *u.In, Output: max(*u.Out, u.All-*u.In), Remembered: u.Details.Remembered}
	if used.Input < 1 || *u.Out < 0 || used.Remembered < 0 || used.Remembered > used.Input || max(used.Input, used.Output) > mostTokens {
		return prices.Tokens{}, 0, false
	}
	return used, min(max(u.Cached, u.Details.Cached, 0), used.Input), true
}

var codeName = regexp.MustCompile(`^[a-z][a-z_]{1,60}$`)

// codeOf reads only the word for a problem. The rest of the text can hold a part of the key.
func codeOf(body io.Reader) string {
	var said struct {
		Error struct {
			Code any    `json:"code"` // a word or a number
			Type string `json:"type"`
		} `json:"error"`
	}
	json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&said)
	for _, word := range []any{said.Error.Code, said.Error.Type} {
		if text, _ := word.(string); codeName.MatchString(text) {
			return text
		}
	}
	return "refused"
}

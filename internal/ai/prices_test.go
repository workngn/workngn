package ai

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"workbench/internal/aitest"
	"workbench/internal/prices"
)

// Above 100,000 tokens, some models cost more than the list says. A token is at least one byte.
func TestALongTextIsNotPricedTooLow(t *testing.T) {
	t.Parallel()
	for size, want := range map[int]error{longestInput + 1: ErrTooLong, longestInput: nil} {
		most := highest(Anthropic, make([]byte, size), testLength)
		s := &Services{settings: Settings{Now: time.Now}}
		err := func() (err error) {
			defer func() {
				if recover() != nil { // it went on to the database, and there is none here
					err = nil
				}
			}()
			_, err = s.reserve(t.Context(), nil, "", "", Service{}, "small", most, 0)
			return err
		}()
		if !errors.Is(err, want) {
			t.Errorf("%d: %v", size, err)
		}
	}
}

func TestMoneyIsExact(t *testing.T) {
	t.Parallel()
	// With floating-point numbers, ten times 0.1 isn't 1.
	var sum Money
	for range 10 {
		sum += Price{Input: 100}.Cost(tokens{Input: 1_000_000})
	}
	if sum != Dollar {
		t.Error(sum)
	}
	if got := (Price{Input: 75, Output: 450}).Cost(tokens{Input: 3, Output: 2, Remembered: 3}); got != 3*75+57+2*450 { // 56.25 becomes 57
		t.Error(got)
	}
	most := Price{Input: mostPrice, Output: mostPrice}.Cost(tokens{Input: mostTokens, Output: mostTokens, Remembered: mostTokens})
	if most <= 0 || most > 1<<62/1000 {
		t.Errorf("a thousand of these don't fit: %d", most)
	}
	for money, want := range map[Money][2]string{
		0: {"$0.00", "$0.00"}, 1: {"$0.01", "$0.00"}, prices.Cent: {"$0.01", "$0.01"}, 50 * Dollar: {"$50.00", "$50.00"},
		12*Dollar + 40*prices.Cent + 1: {"$12.41", "$12.40"}, Dollar - 1: {"$1.00", "$0.99"},
	} {
		if money.Up() != want[0] || money.Down() != want[1] {
			t.Errorf("%d: %s %s", money, money.Up(), money.Down())
		}
	}
}

// Whatever a company counts for a question, it's never more than we reserved.
func TestTheHighestCostIsEnough(t *testing.T) {
	t.Parallel()
	price := Price{Input: 3, Output: 7}
	for _, company := range []Company{Anthropic, OpenAI, Google, Compatible} {
		_, body, err := connected{company: company, base: "https://ai.example.com"}.question("small", "", testQuestion, testLength)
		if err != nil {
			t.Fatal(err)
		}
		size := int64(len(body)) // at least one byte for each token
		real := tokens{Input: size, Output: testLength}
		if company == OpenAI {
			real.Remembered = size
		}
		if most := price.Cost(highest(company, body, testLength)); price.Cost(real) > most {
			t.Errorf("%s: %d is more than %d", company, price.Cost(real), most)
		}
	}
}

func TestWhatACompanyCounted(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		company Company
		usage   string
		want    spent
	}{
		{Anthropic, `{"input_tokens":9,"output_tokens":4}`, spent{true, tokens{Input: 9, Output: 4}}},
		{OpenAI, `{"prompt_tokens":9,"completion_tokens":4,"prompt_tokens_details":{"cache_write_tokens":7}}`, spent{true, tokens{Input: 9, Output: 4, Remembered: 7}}},
		{Google, `{"total_input_tokens":9,"total_output_tokens":4,"total_thought_tokens":5}`, spent{true, tokens{Input: 9, Output: 9}}},
		{Compatible, `{"prompt_tokens":9,"completion_tokens":0}`, spent{true, tokens{Input: 9}}},

		// None of these says what it cost.
		{Compatible, ``, spent{}},
		{Compatible, `null`, spent{}},
		{Compatible, `{}`, spent{}},
		{Compatible, `[]`, spent{}},
		{Compatible, `{"prompt_tokens":9}`, spent{}},
		{Compatible, `{"completion_tokens":9}`, spent{}},
		{Compatible, `{"prompt_tokens":0,"completion_tokens":0}`, spent{}}, // we did send something
		{Compatible, `{"prompt_tokens":-9,"completion_tokens":1}`, spent{}},
		{Compatible, `{"prompt_tokens":9,"completion_tokens":-1}`, spent{}},
		{Compatible, `{"prompt_tokens":9,"completion_tokens":1.5}`, spent{}},
		{Compatible, `{"prompt_tokens":9,"completion_tokens":100000001}`, spent{}},
		{Compatible, `{"prompt_tokens":9,"completion_tokens":99999999999999999999}`, spent{}},
		{OpenAI, `{"prompt_tokens":9,"completion_tokens":1,"prompt_tokens_details":{"cache_write_tokens":-8}}`, spent{}},
		{OpenAI, `{"prompt_tokens":9,"completion_tokens":1,"prompt_tokens_details":{"cache_write_tokens":10}}`, spent{}},
		{Google, `{"total_input_tokens":9,"total_output_tokens":4,"total_thought_tokens":-3}`, spent{}},
		{Anthropic, `{"prompt_tokens":9,"completion_tokens":4}`, spent{}},
	} {
		if got := usedTokens(tt.company, []byte(tt.usage)); got != tt.want {
			t.Errorf("%s %s: %+v", tt.company, tt.usage, got)
		}
	}
}

// Only a request that certainly cost nothing gives its money back.
func TestWhichFailuresAreFree(t *testing.T) {
	t.Parallel()
	// Each case has its own service, because a request that nobody waits for may still arrive.
	fakeWith := func(reply http.HandlerFunc) (client, connected) {
		ask, services := toFake((&aitest.Server{Reply: reply}).Start(t))
		ask.limit = 300 * time.Millisecond
		return ask, services[OpenAI]
	}
	used := func(ask client, service connected) spent {
		address, body, err := service.question("small", "", testQuestion, testLength)
		if err != nil {
			t.Fatal(err)
		}
		_, used := ask.test(t.Context(), service, address, body)
		return used
	}
	for status, free := range map[int]bool{
		400: true, 401: true, 402: true, 403: true, 404: true, 413: true, 422: true, 429: true, 529: true,
		201: false, 202: false, 203: false, 204: false, 206: false, 302: false, 307: false, 408: false, 409: false, 418: false, 499: false, 500: false, 502: false, 503: false, 504: false,
	} {
		if got := used(fakeWith(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })); got != (spent{known: free}) {
			t.Errorf("%d: %+v", status, got)
		}
	}
	// Whatever the status is, an answer that says what it used costs that. One that doesn't may
	// have cost everything.
	for _, status := range []int{201, 206, 302, 400, 408, 409, 429, 499, 500, 503, 529} {
		for body, want := range map[string]spent{
			`{"choices":[{}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`: {true, tokens{Input: 3, Output: 2}},
			`{"error":{},"usage":{"prompt_tokens":3,"completion_tokens":2}}`:     {true, tokens{Input: 3, Output: 2}},
			`{"choices":[{}]}`: {},
			`{"error":{},"usage":{"prompt_tokens":-3,"completion_tokens":2}}`:    {},
			`{"error":"` + strings.Repeat("x", errorLimit) + `","choices":[{}]}`: {},
		} {
			if got := used(fakeWith(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); io.WriteString(w, body) })); got != want {
				t.Errorf("%d with %.70s: %+v", status, body, got)
			}
		}
	}
	// A refusal is only free if we recognize it.
	const usage = `"usage":{"prompt_tokens":3,"completion_tokens":2}`
	for body, free := range map[string]bool{
		" \n": true,
		"<!DOCTYPE html><title>Not found</title>": true,
		"\n<html><body>Too many</body></html>":    true,
		"{}":                                      true,
		`{"error":"model not found"}`:             true,
		`{"type":"error","error":{"type":"overloaded_error"}}`:                true,
		`{"error":{"code":429,"details":[{"reason":"RATE_LIMIT"}]}}`:          true,
		`{"object":"error","message":"The key is wrong"}`:                     true,
		`{"detail":"Not Found"}`:                                              true,
		`[{"error":{},` + usage + `}]`:                                        false,
		`[{"error":{}}]`:                                                      false,
		`{"error":{"message":"x",` + usage + `}}`:                             false,
		`{"error":{"details":[{"Usage":{}}]}}`:                                false,
		`{"error":{"output_tokens":5}}`:                                       false,
		"data: {\"error\":{}}\n\ndata: {" + usage + "}\n\n":                   false,
		"{\"error\":{}}\n{" + usage + "}":                                     false,
		`{"error":{},` + usage:                                                false,
		`{"error":{"message":"cut o`:                                          false,
		`<html>{` + usage + `}</html>`:                                        false,
		`{"id":"5"}`:                                                          false,
		`{"error":null,"id":"5"}`:                                             false,
		`{"error":{"message":"x"},"usage_metadata":{"prompt_token_count":9}}`: false,
		`{"error":{"message":"x","prompt_token_count":9}}`:                    false,
		`{"error":"x","tokens_used":14}`:                                      false,
		`{"error":false,"response":"Hello"}`:                                  false,
		`{"error":"","result":"Hello"}`:                                       false,
		`{"error":{},"result":"Hello"}`:                                       false,
		`{"errors":[],"result":"Hello"}`:                                      false,
		`{"errors":[{"message":"x"}]}`:                                        true,
		"Too many requests":                                                   false,
		"null":                                                                false,
	} {
		for _, status := range []int{429, 529} {
			if got := used(fakeWith(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); io.WriteString(w, body) })); got != (spent{known: free}) {
				t.Errorf("%d with %q: %+v", status, body, got)
			}
		}
	}
	for name, reply := range map[string]http.HandlerFunc{
		"no answer in time":     func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"the connection breaks": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"half an answer": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			io.WriteString(w, `{"choices":[{}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
		},
		"no JSON":  func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hello") },
		"no usage": func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"choices":[{}]}`) },
	} {
		if got := used(fakeWith(reply)); got.known {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A strange answer that says what it used still cost that.
	if got := used(fakeWith(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
	})); got != (spent{true, tokens{Input: 3, Output: 2}}) {
		t.Errorf("a strange answer: %+v", got)
	}
	ask, nobody := fakeWith(nil)
	nobody.base = "https://127.0.0.1:1"
	if got := used(ask, nobody); got != (spent{known: true}) {
		t.Errorf("nothing was sent: %+v", got)
	}
}

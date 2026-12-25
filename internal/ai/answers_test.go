package ai

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/messages"
	"workbench/internal/secrets"
)

var sentLines = []messages.ThreadLine{
	{ID: "one", AuthorName: "Ana", SentAt: time.Unix(1, 0)},
	{ID: "two", AuthorName: "Bo", SentAt: time.Unix(2, 0), Reply: true},
}

// show writes a summary as short text, such as "decided: Fix it (one two)".
func show(about, decided, open []Point) string {
	var all []string
	for name, points := range map[string][]Point{"about": about, "decided": decided, "open": open} {
		for _, point := range points {
			var ids []string
			for _, source := range point.Sources {
				ids = append(ids, source.MessageID)
			}
			all = append(all, name+": "+point.Text+" ("+strings.Join(ids, " ")+")")
		}
	}
	return strings.Join(all, "; ")
}

func TestReadSummary(t *testing.T) {
	const key = "sk-recognizable-0123456789"
	long := strings.Repeat("é", 400)
	for _, tt := range []struct{ name, answer, want string }{
		{"good", `{"about":[],"decided":[{"text":"Fix it","messages":[1,2]}],"open":[]}`, "decided: Fix it (one two)"},
		{"between other words", "Sure!\n```json\n{\"open\":[{\"text\":\"When?\",\"messages\":[2]}]}\n```\nBye", "open: When? (two)"},
		{"the same source twice", `{"open":[{"text":"When?","messages":[2,2,2]}]}`, "open: When? (two)"},
		{"invented sources", `{"open":[{"text":"a","messages":[0,3,-1,1.5,1e300]},{"text":"b","messages":[]},{"text":"c"},{"text":"d","messages":[99,1]}]}`, "open: d (one)"},
		{"only invented sources", `{"open":[{"text":"a","messages":[7]}]}`, ""},
		{"no points", `{"about":[],"decided":[],"open":[]}`, ""},
		{"empty text", `{"open":[{"text":" \n ","messages":[1]}]}`, ""},
		{"cut off", `{"open":[{"text":"When?","messages":[2]}`, ""},
		{"no JSON", "I can't help with that.", ""},
		{"wrong shape", `{"open":"When?"}`, ""},
		{"nothing", "", ""},
		{"strange sources beside a good one", `{"open":[{"text":"a","messages":[1e999,-1e999,"x",null,{},[1],"2",1.0]}]}`, "open: a (two one)"},
		{"strange points beside a good one", `{"open":[5,null,{"text":7,"messages":[1]},{"text":"a","messages":"all"},{"text":"b","messages":[1]}]}`, "open: b (one)"},
		{"a strange list beside a good one", `{"decided":"nothing","open":[{"text":"b","messages":[1]}]}`, "open: b (one)"},
		{"one more than there are", `{"open":[{"text":"a","messages":[3]},{"text":"b","messages":[2.0]}]}`, "open: b (two)"},
		{"nothing to see", `{"open":[{"text":"\u200d","messages":[1]},{"text":"\u3164 \u2800","messages":[1]},{"text":"\ufe0f\u034f","messages":[1]},{"text":"a","messages":[1]}]}`, "open: a (one)"},
		{"a pile of accents", `{"open":[{"text":"a` + strings.Repeat("\u0301", 299) + `b` + strings.Repeat("\u0301\u200d", 9) + `","messages":[1]}]}`,
			"open: a\u0301\u0301\u0301b\u0301\u200d\u0301\u200d\u0301" + strings.Repeat("\u200d", 7) + " (one)"},
		{"web code stays text", `{"open":[{"text":"<script>alert(1)</script> [x](https://evil.example.com)","messages":[1]}]}`, "open: <script>alert(1)</script> [x](https://evil.example.com) (one)"},
		{"hidden and turned letters", `{"open":[{"text":"a\u202eb\u0000c\u200bd\ne\t f \u200d€ 👍","messages":[1]}]}`, "open: abcd e f \u200d€ 👍 (one)"},
		{"too long", `{"open":[{"text":"` + long + `","messages":[1]}]}`, "open: " + long[:2*299] + "… (one)"},
		{"repeats the key", `{"open":[{"text":"The key is SK recognizable-0123","messages":[1]},{"text":"ok","messages":[1]}]}`, "open: ok (one)"},
	} {
		about, decided, open, usable := readSummary(tt.answer, sentLines, secrets.NewText(key), mostAbout)
		if got := show(about, decided, open); got != tt.want || usable != (tt.want != "") {
			t.Errorf("%s: %q, usable: %v, want %q", tt.name, got, usable, tt.want)
		}
	}
}

func TestAtMostTenPoints(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(`{"text":"x","messages":[1]},`, 50), ",")
	about, decided, open, _ := readSummary(fmt.Sprintf(`{"about":[%s],"decided":[%s],"open":[%s]}`, many, many, many), sentLines, secrets.NewText(""), mostAbout)
	if len(about) != 2 || len(decided) != 4 || len(open) != 4 {
		t.Error(len(about), len(decided), len(open))
	}
}

// The size is counted before the request is written, so both must agree. Otherwise a long thread
// could cost more than was reserved for it.
func TestSizeOfALine(t *testing.T) {
	for _, company := range []Company{Anthropic, OpenAI, Google, Compatible} {
		service := connected{company: company}
		_, empty, _ := service.question("small", threadOrders, "", answerLength)
		size, text := len(empty), ""
		for i, words := range []string{"Hi", `"quoted" \ <b>&`, "日本語 👍 \u2028\x01\n\ttwo"} {
			line := questionLine(i+1, messages.ThreadLine{AuthorName: `A "B"`, Text: words, Files: []string{`Größe "1".pdf`}})
			text += line
			size += sizeInBody(line)
		}
		_, body, _ := service.question("small", threadOrders, text, answerLength)
		if len(body) != size {
			t.Errorf("%s: counted %d bytes, but it has %d", company, size, len(body))
		}
	}
}

// Each company gets our orders apart from the text of the thread.
func TestOrdersAreApart(t *testing.T) {
	for company, want := range map[Company]string{
		Anthropic:  `{"max_tokens":5,"messages":[{"content":"text","role":"user"}],"model":"small","system":"orders"}`,
		OpenAI:     `{"max_completion_tokens":5,"messages":[{"content":"orders","role":"system"},{"content":"text","role":"user"}],"model":"small","store":false}`,
		Google:     `{"generation_config":{"max_output_tokens":5},"input":"text","model":"small","store":false,"system_instruction":"orders"}`,
		Compatible: `{"max_tokens":5,"messages":[{"content":"orders","role":"system"},{"content":"text","role":"user"}],"model":"small"}`,
	} {
		_, body, err := connected{company: company}.question("small", "orders", "text", 5)
		if err != nil || !json.Valid(body) || string(body) != want {
			t.Errorf("%s: %s", company, body)
		}
	}
}

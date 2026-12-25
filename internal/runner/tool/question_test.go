package tool

import (
	"strings"
	"testing"
)

func TestQuestion(t *testing.T) {
	t.Parallel()
	const word = "question-abc"
	for name, test := range map[string]struct{ text, rest, asks string }{
		"as we asked for it":   {"Changed: a\n" + word + ` {"question":"Which?","choices":["a","b"]}`, "Changed: a", "Which?"},
		"in a block of code":   {"a\n```\n" + word + ` {"question":"Which?"}` + "\n```\n", "a\n```", "Which?"},
		"ordinary words":       {"Which one should win?", "Which one should win?", ""},
		"another word":         {`question-xyz {"question":"Which?"}`, `question-xyz {"question":"Which?"}`, ""},
		"not in the last line": {word + ` {"question":"Which?"}` + "\nDone.", ` {"question":"Which?"}` + "\nDone.", ""},
		"in the middle":        {"I write " + word + ` {"question":"Which?"}`, `I write  {"question":"Which?"}`, ""},
		"no JSON":              {word + " Which?", " Which?", ""},
		"an empty command":     {word + ` {"command":" "}`, ` {"command":" "}`, ""},
		"an empty question":    {word + ` {"question":" "}`, ` {"question":" "}`, ""},
	} {
		rest, asked := TakeQuestion(test.text, word)
		if rest != test.rest || (asked == nil) != (test.asks == "") || asked != nil && asked.Text != test.asks {
			t.Errorf("%s: %q, %+v", name, rest, asked)
		}
	}
	if _, asked := TakeQuestion(word+` {"question":"`+strings.Repeat("é", 3000)+`","choices":["a","b","c","d","e"]}`, word); len([]rune(asked.Text)) != mostAsked || len(asked.Choices) != mostChoices {
		t.Errorf("%+v", asked)
	}
	if rest, asked := TakeQuestion(`{"question":"Which?"}`, ""); asked != nil || rest == "" {
		t.Error("without a word, it can't ask")
	}
	long := strings.Repeat("x", 3000)
	if rest, asked := TakeQuestion("Changed: a\n"+word+` {"command":" npm run build","reason":"Why","question":"Which?"}`, word); rest != "Changed: a" || asked == nil || asked.Command != "npm run build" || asked.Text != "Why" {
		t.Errorf("%q %+v", rest, asked)
	}
	if _, asked := TakeQuestion(word+` {"command":"`+long+`"}`, word); asked == nil || asked.Command != long {
		t.Error("a long command was cut, so people would see another one")
	}
}

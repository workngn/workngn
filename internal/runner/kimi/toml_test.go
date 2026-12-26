//go:build darwin || linux

package kimi

import (
	"encoding/json"
	"net"
	"strings"
	"testing"

	"workbench/internal/runner/relay"
)

func TestTextsInTOML(t *testing.T) {
	for text, want := range map[string]string{
		"":                            `""`,
		"kimi-k3.1-pro":               `"kimi-k3.1-pro"`,
		`"`:                           `"\""`,
		`\`:                           `"\\"`,
		`\"`:                          `"\\\""`,
		"a\"]\napi_key = \"b":         `"a\"]\u000Aapi_key = \"b"`,
		"\r\n\t\x00\x1b":              `"\u000D\u000A\u0009\u0000\u001B"`,
		"\x7f\u0085":                  `"\u007F\u0085"`,
		"'''\"\"\"#":                  `"'''\"\"\"#"`,
		"Grüße, 月之暗面 🌙":               `"Grüße, 月之暗面 🌙"`,
		"not \xff UTF-8, and \\u0022": `"not ` + "\ufffd" + ` UTF-8, and \\u0022"`,
	} {
		got := tomlText(text)
		if got != want {
			t.Errorf("%q: %s, not %s", text, got, want)
		}
		// These ways to write a sign mean the same in JSON, so reading it back shows that nothing got lost.
		var back string
		if err := json.Unmarshal([]byte(got), &back); err != nil || back != strings.ToValidUTF8(text, "\ufffd") {
			t.Errorf("%q came back as %q: %v", text, back, err)
		}
	}
	if got := tomlTexts([]string{"Read", `a", "b`}); got != `["Read", "a\", \"b"]` {
		t.Error(got)
	}
	if got := tomlTexts(nil); got != "[]" {
		t.Error(got)
	}
}

// Whatever stands in the name of a model, it adds no line and no setting.
func TestNoSettingFromAModelsName(t *testing.T) {
	listener, err := net.Listen("tcp", net.JoinHostPort(relay.Host(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	between := relay.Start(listener, relay.Service{}, nil, 1)
	defer between.Close(0)
	settings := func(model string) string {
		return work{service: relay.Service{Model: model}}.config(between)
	}
	const bad = "x\"\n[tools]\nenabled = [\"WebSearch\"]\n#\\"
	plain, got := settings("x"), settings(bad)
	if want := strings.Replace(plain, "\nmodel = \"x\"\n", "\nmodel = "+tomlText(bad)+"\n", 1); got != want || got == plain {
		t.Error(got)
	}
	if strings.Count(got, "\n") != strings.Count(plain, "\n") {
		t.Error("it added a line")
	}
}

package main

import (
	"slices"
	"strings"
	"testing"
)

func TestNeed(t *testing.T) {
	t.Parallel()
	allowed := []string{"MIT", "Apache-2.0", "Zlib"}
	for expression, want := range map[string]string{
		"MIT":                        "MIT",
		"Apache-2.0 OR MIT":          "MIT",
		"Apache-2.0/MIT":             "MIT",
		"GPL-3.0 OR Apache-2.0":      "Apache-2.0",
		"(GPL-3.0 OR MIT) AND Zlib":  "MIT Zlib",
		"Zlib OR (MIT AND GPL-3.0)":  "Zlib",
		"MIT AND GPL-3.0":            "",
		"GPL-3.0":                    "",
		"":                           "",
		"(MIT":                       "",
		"MIT WITH Something-unusual": "",
		"Apache-2.0 WITH LLVM-exception OR Apache-2.0 OR MIT": "MIT",
		"MIT AND Apache-2.0 WITH LLVM-exception":              "",
		"SEE LICENSE IN LICENSE.md":                           "",
	} {
		got, ok := need(expression, allowed)
		if ok != (want != "") || ok && strings.Join(got, " ") != want {
			t.Errorf("%q: %v, %v", expression, got, ok)
		}
	}
}

func TestRecognize(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"MIT", "BSD-3-Clause"} {
		text, err := standard.ReadFile("texts/" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		if got := recognize(string(text)); got != name {
			t.Errorf("%s: %q", name, got)
		}
		if got := recognize(string(text) + "\nCommons Clause License Condition v1.0"); got != "" {
			t.Errorf("%s with one more condition: %q", name, got)
		}
	}
	mozilla, err := standard.ReadFile("texts/MPL-2.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "All rights reserved.", string(mozilla)} {
		if got := recognize(text); got != "" {
			t.Errorf("%.20q: %q", text, got)
		}
	}
}

func TestCheckNamesWhatIsWrong(t *testing.T) {
	t.Parallel()
	fine := part{name: "fine", version: "1", license: "MIT", texts: []string{"text"}}
	if err := check([]part{fine}, []string{"MIT"}); err != nil {
		t.Error(err)
	}
	wrong := []part{fine, {name: "strange", version: "2", texts: []string{"text"}}, {name: "bare", version: "3", license: "MIT"}}
	err := check(wrong, []string{"MIT"})
	if err == nil || !strings.Contains(err.Error(), "strange 2") || !strings.Contains(err.Error(), "bare 3") || strings.Contains(err.Error(), "fine") {
		t.Error(err)
	}
}

func TestWriteKeepsEveryPackageAndEachTextOnce(t *testing.T) {
	t.Parallel()
	got := string(write("server", "1.2.3", []part{
		{name: "a", version: "1", license: "MIT", texts: []string{"SAME"}},
		{name: "b", version: "2", license: "MPL-2.0", source: "https://example.com/b", texts: []string{"OTHER"}},
		{name: "c", version: "3", license: "MIT", texts: []string{"SAME"}},
	}))
	for _, want := range []string{"/tree/v1.2.3\n", "== a 1 (MIT)\n== c 3 (MIT)\n\nSAME\n", "== b 2 (MPL-2.0)\n   Its source: https://example.com/b\n\nOTHER\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in:\n%s", want, got)
		}
	}
	if strings.Count(got, "SAME") != 1 {
		t.Error("the same text is there twice")
	}
}

// The runner has one library so far, and Go itself.
func TestGoParts(t *testing.T) {
	t.Chdir("../..")
	parts, err := goParts("./cmd/runner")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range parts {
		names = append(names, p.name)
	}
	if !slices.Contains(names, "Go") || !slices.Contains(names, "github.com/coder/websocket") {
		t.Error(names)
	}
}

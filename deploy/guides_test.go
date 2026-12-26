package deploy

import (
	"os"
	"strings"
	"testing"
)

// The guides on the website and docs/own-server.md describe the same server. scripts/rehearse-server.sh compares their
// commands too, but it runs only once a week.
func TestGuidesHaveTheSameCommands(t *testing.T) {
	own := map[string]bool{}
	for _, code := range codeBlocks(t, "../docs/own-server.md") {
		own[code] = true
	}
	for _, page := range []string{"install", "settings", "backup"} {
		blocks := codeBlocks(t, "../docs/guides/"+page+".md")
		if len(blocks) == 0 {
			t.Errorf("docs/guides/%s.md has no code any more", page)
		}
		for _, code := range blocks {
			if !own[code] {
				t.Errorf("docs/own-server.md doesn't have this code of docs/guides/%s.md word for word:\n%s", page, code)
			}
		}
	}
}

// Without what a guide shows only once there is a version: between "::: with" and the next line with ":::".
func codeBlocks(t *testing.T, path string) (blocks []string) {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	inside, later, indent := false, false, 0
	var code strings.Builder
	for line := range strings.Lines(string(text)) {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case !inside && strings.HasPrefix(trimmed, ":::"):
			words := strings.Fields(trimmed)
			later = len(words) > 1 && words[1] == "with"
		case later:
		case strings.HasPrefix(trimmed, "```"):
			if inside {
				blocks = append(blocks, code.String())
			}
			inside, indent = !inside, len(line)-len(trimmed)
			code.Reset()
		case inside:
			code.WriteString(line[min(indent, len(line)-len(trimmed)):])
		}
	}
	if inside {
		t.Fatalf("a piece of code in %s has no end", path)
	}
	return blocks
}

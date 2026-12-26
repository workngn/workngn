package runner

import (
	"strings"
	"testing"

	"workbench/internal/runner/programs"
)

// Each sentence tells people once what to do, and nobody has to install what is there already.
func TestWhatClaudeCodeNeedsMore(t *testing.T) {
	for _, one := range []struct {
		words   string
		names   string
		install int
	}{
		{moreWords(false, nil), "bubblewrap and socat", 1},
		{moreWords(true, nil), "Sandbox Runtime", 1},
		{moreWords(false, programs.ErrBlocked), "doesn't let bubblewrap start", 0},
	} {
		if !strings.Contains(one.words, one.names) || strings.Count(one.words, "Install") != one.install || strings.Count(one.words, "heck again.") != 1 || strings.Contains(one.words, "..") {
			t.Errorf("%q", one.words)
		}
		t.Log(one.words)
	}
}

package tool

import (
	"strings"
	"testing"
)

func TestTerminalLog(t *testing.T) {
	h := NewHider("")
	text := "start\r\n" + strings.Repeat("running\r", 1000) + "\x1b[2K\x1b[?25l\x1b[32mready\x1b[0m\x1b[?25h\r\nend"
	if got := h.Event(Output, text, ""); got.Text != "start\nready\nend" || got.Cut {
		t.Errorf("got %.60q", got.Text)
	}
}

// An unfinished title for the window must not swallow the rest.
func TestTerminalTitle(t *testing.T) {
	h := NewHider("")
	if got := h.Event(Output, "a\x1b]0;title\x07b\x1b]0;never ends\nthe rest", "").Text; got != "ab\nthe rest" {
		t.Errorf("got %q", got)
	}
}

// People check what an agent ran. So nothing in a command may make another part of it disappear.
func TestACommandHidesNothing(t *testing.T) {
	h := NewHider("")
	for _, command := range []string{"rm -r work\recho hello", "echo \x1b]0;$(rm -r work)\x07hello"} {
		if got := h.Event(Ran, command, "").Text; !strings.Contains(got, "rm -r work") {
			t.Errorf("%q is shown as %q", command, got)
		}
	}
}

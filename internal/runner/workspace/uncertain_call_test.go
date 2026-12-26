package workspace

import (
	"testing"

	"workbench/internal/api"
)

func TestCheckBeforeRepeatingAnUncertainCall(t *testing.T) {
	for _, text := range []string{"", "Try again"} {
		got, ok := Say("Sentry", api.ToolCallAnswer{State: api.ToolCallUnknown, Text: text})
		if ok || got != "There was no clear answer, so nobody knows if this happened. Check before you try it again. If you can't check, go on without trying again." {
			t.Errorf("unknown call: %q, success %t", got, ok)
		}
	}
}

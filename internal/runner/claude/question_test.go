//go:build darwin || linux

package claude

import (
	"slices"
	"strings"
	"testing"

	"workbench/internal/runner/tool"
)

// Only the result counts. The word and known secrets reach nobody.
func TestAnAgentThatAsks(t *testing.T) {
	t.Parallel()
	const line = `question-abc {\"question\":\"Is a-secret-key old?\",\"choices\":[\"Yes\"]}`
	for name, test := range map[string]struct {
		task string
		asks bool
	}{
		"in the result":            {`result {"result":"Changed: a\n` + line + `"}`, true},
		"in a result with a error": {`result {"is_error":true,"result":"` + line + `"}`, false},
		"only on the way":          {`repeat question-abc {"question":"Which?"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := pretendJob(t, test.task)
			job.Word, job.Secrets = "question-abc", []string{"a-secret-key"}
			events, end := play(t, job)
			if (end.Asked != nil) != test.asks || strings.Contains(end.Message, "question-abc") || slices.ContainsFunc(events, func(e tool.Event) bool { return strings.Contains(e.Text, "question-abc") }) {
				t.Errorf("%+v %+v", end, events)
			}
			if test.asks && (strings.Contains(end.Asked.Text, "a-secret-key") || end.Message != "Changed: a" || len(end.Asked.Choices) != 1) {
				t.Errorf("%+v", end)
			}
		})
	}
}

package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"workbench/internal/skills"
)

func TestSkillRefusalsExplainTheRule(t *testing.T) {
	for err, want := range map[error]string{
		skills.ErrInvalidSource: "one line of up to 300 characters",
		skills.FileError{Path: "SKILL.md", Err: skills.ErrInvalidFile}: `SKILL.md\" isn't text, or it has more than 200 KB`,
	} {
		reply := httptest.NewRecorder()
		writeProblem(reply, err)
		if reply.Code != 400 || !strings.Contains(reply.Body.String(), want) {
			t.Errorf("%v: %d %s", err, reply.Code, reply.Body)
		}
	}
}

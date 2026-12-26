package skills

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"workbench/internal/events"
)

func (s *Service) TestLog() *events.Log { return s.log }

func TestUnusableInstructionsNameTheFile(t *testing.T) {
	for _, text := range []string{"bad\x00text", strings.Repeat("a", fileLimit+1)} {
		_, err := unpack(bytes.NewReader(pack(file("SKILL.md", text))), place{owner: "acme", project: "tools"})
		var problem FileError
		if !errors.As(err, &problem) || problem.Path != "SKILL.md" || !errors.Is(err, ErrInvalidFile) {
			t.Errorf("unusable instructions: %v", err)
		}
	}
}

// Use the existing GitHub servers from the external tests, without exposing
// a way to redirect imports in the application.
func (s *Service) PretendGitHub(t *testing.T, revision string, files ...File) {
	p := newPretend(t)
	if revision == "" {
		p.first = 404
	} else {
		entries := make([]any, len(files))
		for i, f := range files {
			entries[i] = file(f.Path, f.Text)
		}
		p.archive = packWith(revision, entries...)
	}
	s.github = p.gitHub
}

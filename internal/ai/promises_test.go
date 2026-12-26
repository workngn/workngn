package ai

import (
	"slices"
	"testing"

	"workbench/internal/secrets"
)

func TestEachSourceNamesItsOwnWriter(t *testing.T) {
	answer := `{"open":[{"text":"When?","messages":[2,1],"author":"Someone else"}]}`
	_, _, open, ok := readSummary(answer, sentLines, secrets.NewText(""), mostAbout)
	want := []Source{
		{MessageID: "two", Author: "Bo", SentAt: sentLines[1].SentAt},
		{MessageID: "one", Author: "Ana", SentAt: sentLines[0].SentAt},
	}
	if !ok || len(open) != 1 || !slices.Equal(open[0].Sources, want) {
		t.Errorf("sources for the question: %+v", open)
	}
}

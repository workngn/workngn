package runner

import (
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

func TestLogOrderAfterClockCorrection(t *testing.T) {
	var log RunLog
	log.Append(tool.Event{Kind: tool.Note, Text: "first"})
	log.lines[0].HappenedAt = time.Now().Add(48 * time.Hour)
	log.Append(tool.Event{Kind: tool.Note, Text: "second"})
	log.Finish()
	err := log.Send(func(batch api.NewRunLog) error {
		lines := batch.Lines
		if len(lines) != 2 || lines[0].Number != 1 || lines[0].Text != "first" ||
			lines[1].Number != 2 || lines[1].Text != "second" || !lines[1].HappenedAt.Before(lines[0].HappenedAt) {
			t.Fatalf("lines out of order: %v", lines)
		}
		return nil
	})
	if err != nil || log.last != 2 || len(log.next()) != 0 {
		t.Fatalf("sending the log: %v, %d lines", err, log.last)
	}
}

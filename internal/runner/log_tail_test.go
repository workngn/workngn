package runner

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

func TestCountCutLogText(t *testing.T) {
	h := tool.NewHider("")
	j := &journal{}
	j.add(h.Event(tool.Output, strings.Repeat("x", 1000000)+"é", ""))
	if line := j.lines[0]; !line.Cut || !strings.HasPrefix(line.Text, "[967234 bytes left out]\n") || !strings.HasSuffix(line.Text, "é") {
		t.Errorf("got %.36q", line.Text)
	}
}

func TestRetryFullLogBeforeAndAfterFinish(t *testing.T) {
	var log RunLog
	for range 400 {
		log.Append(tool.Event{Kind: tool.Output, Text: strings.Repeat("x", 32<<10)})
	}
	var saved []api.RunLogLine
	attempt := 0
	post := func(batch api.NewRunLog) error {
		attempt++
		if attempt == 2 || attempt == 8 {
			return io.ErrUnexpectedEOF
		}
		for _, line := range batch.Lines {
			if line.Number <= len(saved) {
				if line != saved[line.Number-1] {
					t.Fatal("changed on retry", line.Number)
				}
				continue
			}
			if line.Number != len(saved)+1 || line.Text == "" {
				t.Fatal("missing or unfinished line", line.Number)
			}
			saved = append(saved, line)
		}
		if attempt == 5 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	for range 3 {
		if log.Send(post) != io.ErrUnexpectedEOF {
			t.Fatal("expected a lost connection")
		}
	}
	if err := log.Send(post); err != nil || len(saved) == 0 {
		t.Fatalf("live send: %v, %d lines", err, len(saved))
	}
	log.Append(tool.Event{Kind: tool.Said, Text: "done"})
	log.Finish()
	want := slices.Concat(saved, log.lines)
	if err := log.Send(post); err != nil || !slices.Equal(saved, want) || saved[len(saved)-1].Text != "done" {
		t.Fatalf("final send: %v, %d lines", err, len(saved))
	}
}

func TestFullLogKeepsItsEnd(t *testing.T) {
	j := &journal{}
	for i := range 400 {
		j.add(tool.Event{Kind: tool.Output, Text: fmt.Sprintf("%032768d", i)})
	}
	j.add(tool.Event{Kind: tool.Said, Text: "why it ended"})
	j.Finish()
	size, skipped, next := 0, 0, 0
	for i, line := range j.lines {
		size += len(line.Text) + len(line.File) + 50
		if line.Number != i+1 {
			t.Fatal("wrong number", line.Number)
		}
		switch line.Kind {
		case "note":
			if line.Text == almostFull {
				continue
			}
			if _, err := fmt.Sscanf(line.Text, "%d lines left out", &skipped); err != nil {
				t.Fatal(line.Text)
			}
			next += skipped
		case "output":
			if line.Text != fmt.Sprintf("%032768d", next) {
				t.Fatal("wrong output at", i)
			}
			next++
		}
	}
	if next != 400 || skipped == 0 || size > journalMax || j.lines[len(j.lines)-1].Text != "why it ended" {
		t.Fatalf("through %d, skipped %d, size %d, last %.25q", next, skipped, size, j.lines[len(j.lines)-1].Text)
	}
}

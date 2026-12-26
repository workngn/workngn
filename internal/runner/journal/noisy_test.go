//go:build !windows

package journal_test

import (
	"fmt"
	"io"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner"
	"workbench/internal/runner/tool"
)

func heap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func TestNoisyRun(t *testing.T) {
	var log runner.RunLog
	h := tool.NewHider("", "private-marker")
	const count = 500_000
	const seconds = int(10 * time.Minute / time.Second)
	base := heap()
	var peak int64
	log.Append(tool.Event{Kind: tool.Said, Text: "Starting"})
	log.Append(tool.Event{Kind: tool.Ran, Text: "test"})
	offline := 0
	for i := range count {
		if i == 200_000 {
			log.Append(tool.Event{Kind: tool.Said, Text: "Retry?"})
			log.Append(tool.Event{Kind: tool.Note, Text: "Yes"})
		}
		if i == 300_000 {
			log.Append(tool.Event{Kind: tool.Note, Text: "Time limit near"})
		}
		if i == 400_000 {
			log.Append(tool.Event{Kind: tool.Output, Text: "FAIL", Failed: true})
			log.Append(tool.Event{Kind: tool.Ran, Text: "inspect"})
		}
		text := "progress\r\x1b[2Krow " + strconv.Itoa(i) + " private-marker"
		if i%2 == 0 {
			text += "\n"
		}
		log.Append(h.Event(tool.Output, text, ""))
		if (i+1)*seconds/count > offline {
			err := log.Send(func(batch api.NewRunLog) error {
				offline++
				if batch.Lines[0].Number != 1 {
					t.Fatal("advanced while offline")
				}
				return io.ErrUnexpectedEOF
			})
			if err != io.ErrUnexpectedEOF {
				t.Fatal(err)
			}
		}
		if (i+1)%50_000 == 0 {
			peak = max(peak, heap()-base)
		}
	}
	t.Logf("peak sampled live heap above baseline: %d bytes", peak)
	if peak > 64<<20 || offline != seconds {
		t.Fatalf("heap %d, attempts %d", peak, offline)
	}
	row, number, size, gaps := 0, 0, 0, 0
	var steps []string
	receive := func(batch api.NewRunLog) error {
		for _, line := range batch.Lines {
			number++
			size += len(line.Text) + len(line.File) + 50
			if line.Number != number {
				t.Fatalf("got %d after %d", line.Number, number-1)
			}
			switch {
			case strings.HasPrefix(line.Text, "row "):
				if line.Text != fmt.Sprintf("row %d [hidden]", row) {
					t.Fatalf("expected row %d, got %.30q after %q", row, line.Text, steps)
				}
				row++
			case strings.HasSuffix(line.Text, "left out because the log is full."):
				var n int
				if _, err := fmt.Sscanf(line.Text, "%d lines left out because the log is full.", &n); err != nil || n <= 0 {
					t.Fatal(line.Text)
				}
				row += n
				gaps++
			case strings.HasPrefix(line.Text, "The log is almost full."):
			default:
				steps = append(steps, fmt.Sprintf("%d %s", row, line.Text+line.File))
			}
		}
		return nil
	}
	// Catch up while the run is still going, then send the last steps.
	if err := log.Send(receive); err != nil || number == 0 {
		t.Fatalf("catch up: %d events, %v", number, err)
	}
	log.Append(h.Event(tool.Output, strings.Repeat("z", 4<<20), ""))
	log.Append(tool.Event{Kind: tool.Changed, File: "fix.go"})
	log.Append(tool.Event{Kind: tool.Said, Text: "Done"})
	log.Finish()

	if err := log.Send(receive); err != nil {
		t.Fatal(err)
	}
	t.Logf("sent %d events, %d bytes, %d gaps; steps %q", number, size, gaps, steps)
	want := []string{
		"0 Starting", "0 test",
		"200000 Retry?", "200000 Yes",
		"300000 Time limit near",
		"400000 FAIL", "400000 inspect",
		"500000 [4194304 bytes left out]\n", "500000 fix.go", "500000 Done",
	}
	if size > 10<<20 || row != count || gaps != 4 || !slices.Equal(steps, want) {
		t.Fatalf("wrong retained steps or gaps at row %d", row)
	}
}

func TestNoisyShortLinesReleaseTheirInput(t *testing.T) {
	var log runner.RunLog
	base := heap()
	for range 64 {
		log.Append(tool.Event{Kind: tool.Output, Text: strings.Repeat("x", 1<<20)[:8]})
	}
	used := heap() - base
	runtime.KeepAlive(&log)
	if used > 8<<20 {
		t.Fatalf("512 bytes of text kept %d bytes live", used)
	}
}

func TestNoisyFailuresLeaveRoomForRunNotes(t *testing.T) {
	var log runner.RunLog
	failed := tool.Event{Kind: tool.Output, Failed: true, Text: "failure"}
	for range 200_000 {
		log.Append(failed)
	}
	log.Append(tool.Event{Kind: tool.Note, Text: "Limit reached"})
	for range 200_000 {
		log.Append(failed)
	}
	log.Finish()
	notes := 0
	err := log.Send(func(batch api.NewRunLog) error {
		for _, line := range batch.Lines {
			if line.Text == "Limit reached" {
				notes++
			}
		}
		return nil
	})
	if err != nil || notes != 1 {
		t.Fatalf("got %d limit notes: %v", notes, err)
	}
}

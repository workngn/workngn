package connected

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestToolUnreachableLog(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	defer slog.SetDefault(before)
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	talk := client{}.talkTo(target{address: "://MARK"})
	_, _, problem := talk.ask(t.Context(), "initialize", nil)
	if problem != Unreachable || !strings.Contains(log.String(), "tool unreachable") || strings.Contains(log.String(), "MARK") {
		t.Error("missing safe tool diagnosis")
	}
}

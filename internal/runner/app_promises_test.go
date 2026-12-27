package runner

import (
	"net/http"
	"strings"
	"testing"

	"workbench/internal/api"
)

// The only copy of the answer is still in memory while the server is away.
func TestAppStaysBusyUntilTheAnswerArrives(t *testing.T) {
	var sent strings.Builder
	r := &Runner{app: &app{}, out: &sent}
	status := http.StatusServiceUnavailable
	r.transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	})
	q := questions{
		id: "one", of: "project", busy: r.tellWork,
		server:   r.serverAt("https://example.com", keyFrom("")),
		projects: func() ([]string, error) { return []string{"project"}, nil },
		result:   &api.ChatAnswerResult{State: api.ChatAnswered, Text: "In main.go."},
	}
	if err := q.tell(t.Context()); err == nil || sent.Len() != 0 || q.result == nil || q.result.Text != "In main.go." {
		t.Fatalf("while offline: %v, %q", err, sent.String())
	}
	status = http.StatusNoContent
	if err := q.tell(t.Context()); err != nil || sent.String() != `{"kind":"work","tickets":[]}`+"\n" {
		t.Fatalf("after delivery: %v, %q", err, sent.String())
	}
}

func TestAppKeepsLowerLimitsDespiteSpaces(t *testing.T) {
	if got := changedMeanwhile("50", " 50 ", "12"); got != "12" {
		t.Errorf("a space restored the old daily limit: %q", got)
	}
}

func TestAppKeepsTheNewBranchAndEditedCommands(t *testing.T) {
	shown := typedRules{From: "main", Commands: "go test *", Approve: true}
	typed := shown
	typed.Commands = "go vet *"
	now := typedRules{From: "stable", Commands: "make"}
	want := typedRules{From: "stable", Commands: "go vet *"}
	if got := typed.after(shown, now); got != want {
		t.Errorf("after a terminal edit: %+v", got)
	}
}

func TestAppWarnsWhenPrepareHasNoBranch(t *testing.T) {
	now := rules{Prepare: "make"}
	for _, line := range now.lines("") {
		if line.Label == "Prepare with" && line.Value == "make" &&
			strings.Contains(line.Risk, "won't run until you also choose a branch") && strings.Contains(now.risks(), line.Risk) {
			return
		}
	}
	t.Error("the app and terminal must both explain why prepare won't run")
}

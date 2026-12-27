package opencode

import (
	"encoding/json"
	"testing"

	"workbench/internal/runner/tool"
)

func TestNewNotification(t *testing.T) {
	var tr translator
	var u update
	if err := json.Unmarshal([]byte(`{"sessionUpdate":"future","content":"Approve this."}`), &u); err != nil {
		t.Fatal(err)
	}
	events, wrong := tr.update(u)
	if wrong != "" || len(events) != 1 || events[0].Kind != tool.Note || events[0].Text != "OpenCode sent something new that Workngn doesn't know. It isn't shown here." {
		t.Errorf("%+v %q", events, wrong)
	}
}

func TestNoModelOffered(t *testing.T) {
	var o options
	if err := json.Unmarshal([]byte(`[{"id":"model","options":[]},{"id":"mode","currentValue":"workbench"}]`), &o); err != nil {
		t.Fatal(err)
	}
	if got := o.check(false, "retired"); got != "it doesn't offer retired. The computer's owner can choose another model in the runner" {
		t.Error(got)
	}
}

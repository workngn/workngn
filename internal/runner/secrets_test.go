package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// secretsServer answers with these values. nil means that the owner took the secret away.
func secretsServer(t *testing.T, values map[string]*string) server {
	t.Helper()
	page := httptest.NewServer(http.HandlerFunc(func(to http.ResponseWriter, asked *http.Request) {
		name, ok := strings.CutPrefix(asked.URL.Path, "/api/v1/runner/runs/"+aRun.Id+"/secrets/")
		value, known := values[name]
		if asked.Method != "POST" || !ok || !known {
			to.WriteHeader(http.StatusNotFound)
			json.NewEncoder(to).Encode(api.Problem{Code: api.NotFound, Message: "No such secret."})
			return
		}
		json.NewEncoder(to).Encode(api.SecretForRun{Website: "example.com", Value: value})
	}))
	t.Cleanup(page.Close)
	return server{address: page.URL, key: newKey(), client: page.Client()}
}

func wants(names ...string) api.RunForRunner {
	run := aRun
	list := []api.AgentTextSecret{}
	for _, name := range names {
		list = append(list, api.AgentTextSecret{Name: name, Website: "example.com"})
	}
	run.Text.Secrets = &list
	return run
}

// Every value is known to the hider before anybody hears of it, and no text of ours has it.
func TestARunGetsItsSecrets(t *testing.T) {
	t.Parallel()
	first, second := "the-first-made-up-value", "the second  made-up value"
	from := secretsServer(t, map[string]*string{"NODE_AUTH_TOKEN": &first, "OTHER": &second, "GONE": nil})
	var said []string
	notes := &secretNotes{t.TempDir(), &usedKeys{}}
	list, err := giveSecrets(t.Context(), from, wants("GONE", "NODE_AUTH_TOKEN", "OTHER"), notes, func(event tool.Event) {
		if known := notes.keys.list(); !slices.Equal(known, []string{first, second}) {
			t.Errorf("the hider knows only %q, but we say %q", known, event.Text)
		}
		said = append(said, event.Text)
	})
	if err != nil || len(list) != 2 || list[0].Name != "NODE_AUTH_TOKEN" || list[0].Website != "example.com" || list[0].value.reveal() != first || list[1].value.reveal() != second {
		t.Fatalf("%v, %v", list, err)
	}
	if want := []string{"The agent's owner took 1 secret away, so the agent works without.", "The computer got 2 secrets for the agent from its owner."}; !slices.Equal(said, want) {
		t.Errorf("%q", said)
	}
	if text := fmt.Sprintf("%v %+v %#v", list, list, said); strings.Contains(text, first) || strings.Contains(text, second) {
		t.Errorf("a value shows up when it's printed: %s", text)
	}
	if list, err := giveSecrets(t.Context(), from, aRun, notes, nil); err != nil || list != nil {
		t.Errorf("a run without secrets: %v, %v", list, err)
	}
}

func TestWithoutItsSecretsNothingStarts(t *testing.T) {
	t.Parallel()
	good, short, lines, spaces := "a-made-up-value", "short", "a-made-up\nvalue", "a  b  c  d"
	from := secretsServer(t, map[string]*string{"GOOD": &good, "SHORT": &short, "LINES": &lines, "SPACES": &spaces, "PATH": &good, "LD_PRELOAD": &good, "GIT_SSH_COMMAND": &good, "small": &good})
	open := from
	open.address = "http://chat.example.com"
	for name, one := range map[string]struct {
		from server
		run  api.RunForRunner
	}{
		"a no from the server": {from, wants("GOOD", "UNKNOWN")}, "too short to hide": {from, wants("SHORT")}, "two lines": {from, wants("LINES")}, "mostly spaces": {from, wants("SPACES")},
		"small letters": {from, wants("small")}, "twice": {from, wants("GOOD", "GOOD")}, "no https": {open, wants("GOOD")},
		"where programs are": {from, wants("PATH")}, "what programs load": {from, wants("LD_PRELOAD")}, "what Git starts": {from, wants("GIT_SSH_COMMAND")},
	} {
		list, err := giveSecrets(t.Context(), one.from, one.run, &secretNotes{t.TempDir(), &usedKeys{}}, func(event tool.Event) { t.Errorf("%s: we say %q", name, event.Text) })
		if list != nil || !errors.As(err, new(noSecrets)) || strings.Contains(err.Error(), "a-made-up") {
			t.Errorf("%s: %v, %v", name, list, err)
		}
		if end := notStarted(err, false); end.State != tool.Failed || end.Reason != "no-secrets" || !end.Known() || end.Cost != 0 {
			t.Errorf("%s: %+v", name, end)
		}
	}
}

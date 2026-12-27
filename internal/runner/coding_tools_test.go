//go:build darwin || linux

package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/buildinfo"
	"workbench/internal/runner/tool"
)

// connectTool is the owner's yes to one tool.
func (w *session) connectTool(name api.CodingTool) string {
	w.t.Helper()
	shown, err := w.asks(func() error { return w.runner.ConnectCodingTools(w.t.Context(), string(name)) }, "yes")
	if err != nil {
		w.t.Fatal(err, shown)
	}
	return shown
}

// connects is the same without the question.
func (w *session) connects(tools ...api.CodingTool) {
	w.t.Helper()
	if err := w.runner.changeConnected(w.t.Context(), func(now *connectedTools) error { now.Tools = tools; return nil }); err != nil {
		w.t.Fatal(err)
	}
}

// Nobody has said yes to Claude Code on a new computer, so nothing starts there, also not with a key and a folder.
func TestNothingIsConnectedAtFirst(t *testing.T) {
	w, place, _ := realOne(t)
	if err := place.Save(t.Context(), pretendKey); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(w.runner.connectedPath()); err != nil {
		t.Fatal(err)
	}
	if got := w.refusal(aRun); w.chosenTools() != "[]" || !strings.Contains(got, "hasn't connected Claude Code") {
		t.Errorf("%s: %s", w.chosenTools(), got)
	}
	if one := w.runner.toolsForServer(t.Context()).Tools[0]; one.Connected == nil || *one.Connected {
		t.Errorf("the page doesn't hear it: %+v", one)
	}
	if err := w.runner.Check(t.Context()); err != nil || !strings.Contains(w.text(), "No coding tool is connected yet") {
		t.Errorf("%v %s", err, w.text())
	}
	shown := w.connectTool(api.ToolClaude)
	for _, needed := range []string{"goes to Anthropic", "a million tokens cost US$", "US$50 a day for all runs"} {
		if !strings.Contains(shown, needed) {
			t.Errorf("%q isn't in %s", needed, shown)
		}
	}
	a, _ := w.begin(aRun)
	if end, log := ends(t, a); end.State != tool.Finished {
		t.Errorf("%+v %v", end, log)
	}
}

// allTools has a pretend Claude Code, Codex and OpenCode, of which only Claude Code is connected.
func allTools(t *testing.T) *session {
	w, _ := openCodeProject(t)
	if err := w.runner.DisconnectCodingTool(t.Context(), "opencode"); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	find := w.runner.find
	w.runner.find = func(name string) (string, error) {
		if name == "codex" {
			return self, nil
		}
		return find(name)
	}
	w.runner.codexOn = true
	return w
}

func (w *session) chosenTools() string {
	w.t.Helper()
	now, err := w.runner.connectedTools()
	if err != nil {
		w.t.Fatal(err)
	}
	return fmt.Sprint(now.Tools)
}

// Each tool has its own question, which names the company, the price and the limits. A no to one changes nothing for
// the others.
func TestConnectingCodingTools(t *testing.T) {
	w := allTools(t)
	if now := w.chosenTools(); now != "[claude]" {
		t.Fatal(now)
	}
	shown, err := w.asks(func() error { return w.runner.ConnectCodingTools(t.Context()) }, "no", "yes")
	if err != nil {
		t.Fatal(err)
	}
	codex, openCode, both := strings.Cut(shown, "May agents on this computer use Codex?")
	if !both || !strings.Contains(openCode, "May agents on this computer use OpenCode?") {
		t.Fatalf("two questions: %s", shown)
	}
	for _, needed := range []string{"goes to OpenAI", "a million tokens cost US$", "past its cost limit", "US$50 a day for all runs", "opens no project"} {
		if !strings.Contains(codex, needed) {
			t.Errorf("Codex: %q isn't in %s", needed, codex)
		}
	}
	for _, needed := range []string{localModel, "goes to this program", "US$50 a day for all runs", "opens no project"} {
		if !strings.Contains(openCode, needed) {
			t.Errorf("OpenCode: %q isn't in %s", needed, openCode)
		}
	}
	if now := w.chosenTools(); now != "[claude opencode]" {
		t.Error(now)
	}
	if chosen, err := w.runner.rulesFor(appID); err != nil || chosen != nil && chosen.OpenCode {
		t.Errorf("it opened a project: %+v %v", chosen, err)
	}

	w.runner.find = nothing // Codex is gone
	if err := w.runner.ConnectCodingTools(t.Context(), "codex"); err == nil || !strings.Contains(err.Error(), "wasn't found") {
		t.Error(err)
	}
	for word, why := range map[string]string{"opencode": "connected already", "kimi": "no other coding tool", "cursor": "don't know"} {
		if err := w.runner.ConnectCodingTools(t.Context(), word); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", word, err)
		}
	}
}

// A connected tool that is gone stays connected, and the list says what is wrong. Disconnecting takes away only one.
func TestTheListOfCodingTools(t *testing.T) {
	w := allTools(t)
	w.connectTool(api.ToolCodex)
	find := w.runner.find
	w.runner.find = nothing
	if err := w.runner.CodingTools(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.text(), "Codex wasn't found.") || w.chosenTools() != "[claude codex]" {
		t.Errorf("%s %s", w.chosenTools(), w.text())
	}
	w.runner.find = find
	for _, name := range []string{"Claude Code", "codex"} {
		if err := w.runner.DisconnectCodingTool(t.Context(), name); err != nil {
			t.Fatal(err)
		}
		if err := w.runner.DisconnectCodingTool(t.Context(), name); err == nil {
			t.Errorf("%s was disconnected twice", name)
		}
	}
	if now := w.chosenTools(); now != "[]" { // and not Claude Code again
		t.Error(now)
	}
	if w.connectTool(api.ToolOpenCode); w.chosenTools() != "[opencode]" {
		t.Error(w.chosenTools())
	}
}

// The owner must read which company gets everything, also for Claude Code.
func TestTheQuestionNamesTheCompany(t *testing.T) {
	w := allTools(t)
	for name, who := range map[api.CodingTool]string{api.ToolClaude: "Anthropic", api.ToolCodex: "OpenAI", api.ToolKimi: "Moonshot AI"} {
		risks, err := w.runner.connectRisks(t.Context(), name)
		if shown := strings.Join(risks, " "); err != nil || !strings.Contains(shown, "reads goes to "+who+".") || !strings.Contains(shown, "your own API key of "+who+".") {
			t.Errorf("%s: %v %s", name, err, shown)
		}
	}
}

// Without a yes on this computer, nothing starts and no copy is made. The yes is looked at anew each time.
func TestOnlyConnectedToolsStart(t *testing.T) {
	w, _ := codexProject(t)
	if _, err := w.rules(true, "main", "", "", "", "", "", "", "yes", "yes"); err != nil {
		t.Fatal(err)
	}
	d, err := w.runner.desk(ownFolder(w.runner.home), newKey())
	if err != nil {
		t.Fatal(err)
	}
	refused := func(why string, run api.RunForRunner) {
		t.Helper()
		_, err := w.runner.beginner("/this/must/never/start", server{key: newKey()}, d)(context.Background(), d.home(run.Id), run, nil)
		if err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", why, err)
		}
	}
	for _, name := range []string{"codex", "claude"} {
		if err := w.runner.DisconnectCodingTool(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	refused("hasn't connected Codex", withCodex(aRun))
	refused("hasn't connected Codex", withCodex(followUp())) // it goes on after an answer
	refused("hasn't connected Claude Code", aRun)
	path := w.runner.connectedPath()
	for _, broken := range []string{"", "{", `{"tools":["claude","something"]}`} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		refused("can't be read", aRun)
	}
	if copies, _ := filepath.Glob(filepath.Join(w.runner.home, "workbench-runs", "*")); len(copies) > 0 {
		t.Error(copies)
	}
}

// Preparing a copy can take minutes. Whoever disconnects a tool in the meantime has said no in time.
func TestDisconnectingWhilePreparing(t *testing.T) {
	w, _ := codexProject(t)
	flag := filepath.Join(w.runner.home, "prepared")
	path := w.runner.connectedPath()
	command := fmt.Sprintf(`printf '{"tools":["claude"]}' > '%s'; touch '%s'`, path, flag)
	if _, err := w.rules(true, "main", command, "", "", "", "", "", "yes", "yes"); err != nil {
		t.Fatal(err)
	}
	end, log, _ := w.whole(withCodex(aRun))
	if _, err := os.Stat(flag); err != nil {
		t.Fatalf("it never prepared: %v %s", err, log)
	}
	if end.State == tool.Finished || end.Cost != 0 {
		t.Errorf("%+v %s", end, log)
	}
}

// The app asks the same questions, one after the other, and gets the list.
func TestTheAppConnectsCodingTools(t *testing.T) {
	w := allTools(t)
	before := len(w.text())
	w.startApp(t, "coding-tools", "connect")
	lines := func() (all []map[string]any) {
		for line := range strings.Lines(w.text()[before:]) {
			var message map[string]any
			if json.Unmarshal([]byte(line), &message) == nil {
				all = append(all, message)
			}
		}
		return all
	}
	question := func(count int) map[string]any {
		t.Helper()
		for start := time.Now(); time.Since(start) < patient; time.Sleep(5 * time.Millisecond) {
			seen := 0
			for _, one := range lines() {
				if one["kind"] == "codingToolQuestion" {
					if seen++; seen == count {
						return one
					}
				}
			}
		}
		t.Fatalf("no question number %d in %s", count, w.text()[before:])
		return nil
	}
	first := question(1)
	if first["tool"] != "codex" || !strings.Contains(fmt.Sprint(first["risks"]), "OpenAI") {
		t.Errorf("%v", first)
	}
	w.typeLine(saysYes)
	if second := question(2); second["tool"] != "opencode" {
		t.Errorf("%v", second)
	}
	w.typeLine(`{"kind":"answer","yes":false}`)
	if err := w.end(); err != nil {
		t.Fatal(err)
	}
	all := lines()
	if last := all[len(all)-1]; last["reason"] != "done" || last["text"] != "Done. Connected: Codex." {
		t.Errorf("%v", last)
	}
	if now := w.chosenTools(); now != "[claude codex]" {
		t.Error(now)
	}

	before = len(w.text())
	w.startApp(t, "coding-tools")
	if err := w.end(); err != nil {
		t.Fatal(err)
	}
	all = lines()
	at := slices.IndexFunc(all, func(one map[string]any) bool { return one["kind"] == "codingTools" })
	if at < 0 || len(all[at]["list"].([]any)) != 3 || strings.Contains(fmt.Sprint(all[at]), "workngn-runner") {
		t.Errorf("%v", all)
	}
}

// Beta and Canary have runners with names of their own, and a command with another name would change the wrong one.
func TestConnectingNamesTheRightRunner(t *testing.T) {
	original := buildinfo.Version
	t.Cleanup(func() { buildinfo.Version = original })
	for version, name := range map[string]string{"0.1.0": "workngn-runner", "0.1.0-beta.1": "workngn-runner-beta", "0.1.0-canary.1": "workngn-runner-canary"} {
		buildinfo.Version = version
		w := connected(t)
		w.install(t, "git", "claude")
		if err := w.runner.mayUse(api.ToolClaude); err == nil || !strings.Contains(err.Error(), ": "+name+" coding-tools connect claude") {
			t.Errorf("%s: %v", version, err)
		}
		if err := w.runner.CodingTools(t.Context()); err != nil || !strings.Contains(w.text(), ": "+name+" coding-tools connect [name]") {
			t.Errorf("%s: %v %s", version, err, w.text())
		}
	}
}

// While the computer is online, the server hears of each new choice without a click.
func TestTheServerHearsWhatIsConnected(t *testing.T) {
	w := allTools(t)
	w.run(t)
	hears := func(want string) {
		t.Helper()
		for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			now := "nothing"
			if all := w.server.answers(); len(all) > 0 {
				now = ""
				for _, one := range all[len(all)-1].Tools {
					if one.Connected == nil {
						now += string(one.Tool) + "? "
					} else if *one.Connected {
						now += string(one.Tool) + " "
					}
				}
			}
			if now == want {
				return
			}
			if time.Since(start) > patient {
				t.Fatalf("it hears %q, want %q", now, want)
			}
		}
	}
	change := func(tools ...api.CodingTool) {
		t.Helper()
		if err := w.runner.changeConnected(t.Context(), func(now *connectedTools) error { now.Tools = tools; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	hears("claude ")
	change(api.ToolCodex, api.ToolOpenCode)
	hears("codex opencode ")
	write(t, w.runner.connectedPath(), "{") // nobody can read it, so no agent starts
	hears("")
	w.server.set(func(s *fakeServer) { s.olderTools = true })
	write(t, w.runner.connectedPath(), `{"tools":["claude"]}`)
	hears("claude? codex? opencode? ")
	w.goOffline()
}

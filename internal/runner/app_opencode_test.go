//go:build darwin || linux

package runner

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
	"workbench/internal/prices"
	"workbench/internal/runner/apikey/pretend"
)

func typeService(address, model string) string {
	return fmt.Sprintf(`{"kind":"service","service":{"address":%q,"model":%q}}`, address, model)
}

// waitForMore waits for the message number count of this kind, and returns it.
func (w *session) waitForMore(kind string, count int) map[string]any {
	w.t.Helper()
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if last, all := w.last(kind); all >= count {
			return last
		}
		if time.Since(start) > patient {
			w.t.Fatalf("no %s number %d in %s", kind, count, w.text())
		}
	}
}

// The app refuses what the terminal refuses, in the same words, and saves nothing before the yes.
func TestTheAppChoosesAnAIService(t *testing.T) {
	t.Parallel()
	w := forApp(t) // it works before connecting too
	there := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(there.Close)
	w.startApp(t, "opencode")
	if form := w.waitForMore("service", 1); form["address"] != "" || form["model"] != "" {
		t.Errorf("%v", form)
	}
	w.typeLine(saysYes) // nobody asked for a yes
	w.typeLine(`{"kind":"service"}`)
	for i, one := range [][2]string{{"https://api.openai.com/v1", "coder"}, {"http://ana:hunter2@127.0.0.1/v1", "coder"}, {"http://127.0.0.1:11434/v1", "two words"}, {"", ""}} {
		inTerminal := w.runner.ChooseOpenCodeAI(t.Context(), one[0], one[1])
		w.typeLine(typeService(one[0], one[1]))
		if again := w.waitForMore("serviceAgain", i+1); again["text"] != Sentence(inTerminal) || strings.Contains(fmt.Sprint(again), "hunter2") {
			t.Errorf("%v: %v", one, again)
		}
	}
	w.typeLine(typeService(" "+there.URL+"/v1/ ", " coder:7b "))
	question := w.waitForMore("serviceQuestion", 1)
	if question["address"] != there.URL+"/v1" || question["model"] != "coder:7b" || question["answers"] != true || !strings.Contains(fmt.Sprint(question["risks"]), "Everything that an agent with OpenCode reads") {
		t.Errorf("%v", question)
	}
	w.typeLine(`{"kind":"answer","yes":false}`) // back to the form
	if again := w.waitForMore("serviceAgain", 5); again["text"] != "" {
		t.Errorf("%v", again)
	}
	const silent = "http://127.0.0.1:1/v1" // a port that no other test gets
	w.typeLine(typeService(silent, "coder:7b"))
	if question := w.waitForMore("serviceQuestion", 2); question["answers"] != false {
		t.Errorf("nothing answers there: %v", question)
	}
	if now, err := w.runner.openCodeAI(); err != nil || now != (aiService{}) {
		t.Fatalf("saved too early: %v %v", now, err)
	}
	w.typeLine(saysYes)
	if reason, text := w.ending(); reason != "done" || !strings.Contains(text, "rules of each project") {
		t.Error(reason, text)
	}
	if now, err := w.runner.openCodeAI(); err != nil || now != (aiService{silent, "coder:7b"}) {
		t.Errorf("%v %v", now, err)
	}

	w.shown.Reset()
	w.startApp(t, "opencode") // it begins with what is chosen
	if form := w.waitForMore("service", 1); form["model"] != "coder:7b" {
		t.Errorf("%v", form)
	}
	w.typeLine(`{"kind":"stop"}`)
	if reason, _ := w.ending(); reason != "stopped" {
		t.Error(reason)
	}
	w.shown.Reset()
	w.startApp(t, "opencode", "--delete")
	if reason, text := w.ending(); reason != "done" || !strings.Contains(text, "can't start with OpenCode") {
		t.Error(reason, text)
	}
	if now, err := w.runner.openCodeAI(); err != nil || now != (aiService{}) {
		t.Errorf("%v %v", now, err)
	}
}

// A company needs its key first, and nobody tries whether it answers.
func TestTheAppChoosesACompany(t *testing.T) {
	t.Parallel()
	w := forApp(t)
	company := httptest.NewUnstartedServer(http.NotFoundHandler())
	company.Config.ConnState = func(net.Conn, http.ConnState) { t.Error("something reached the company") }
	company.Start()
	t.Cleanup(company.Close)
	address, place := company.URL+"/v1", &pretend.Place{}
	w.runner.openCodeOn, w.runner.otherKeys, w.runner.companies = true, place, map[string]prices.Company{address: prices.OpenAI}
	w.startApp(t, "opencode")
	w.waitForMore("service", 1)
	w.typeLine(typeService(address, "gpt-6.2-sol"))
	if again := w.waitForMore("serviceAgain", 1); !strings.Contains(fmt.Sprint(again["text"]), "no API key of OpenAI") || again["company"] != "openai" {
		t.Errorf("%v", again)
	}
	if err := place.Save(t.Context(), "openai "+openAIKey); err != nil {
		t.Fatal(err)
	}
	w.typeLine(typeService(address, "gpt-6.2-sol"))
	question := w.waitForMore("serviceQuestion", 1)
	if _, tried := question["answers"]; tried || !strings.Contains(fmt.Sprint(question["risks"]), "reads goes to OpenAI") || !strings.Contains(fmt.Sprint(question["risks"]), "costs money") {
		t.Errorf("%v", question)
	}
	w.typeLine(saysYes)
	if reason, text := w.ending(); reason != "done" || strings.Contains(w.text(), openAIKey) {
		t.Error(reason, text)
	}
	if now := w.runner.openCodeForApp(t.Context()); now["state"] != "chosen" {
		t.Errorf("%v", now)
	}
	if err := place.Delete(t.Context()); err != nil {
		t.Fatal(err)
	}
	if now := w.runner.openCodeForApp(t.Context()); now["state"] != "noKey" {
		t.Errorf("%v", now)
	}
}

// Both companies share one place. The person reads which key goes, and the server hears that there is one.
func TestTheAppEntersTheKeyForOpenCode(t *testing.T) {
	t.Parallel()
	const googleKey = "AIza-made_up-key-0123456789-0123456789x"
	w := withPlace(t, &pretend.Place{})
	place := &pretend.Place{}
	w.runner.openCodeOn, w.runner.otherKeys = true, place
	state := func() any {
		t.Helper()
		w.shown.Reset()
		w.startApp(t, "check")
		<-w.done
		tools, _ := w.last("tools")
		return tools["openCodeKey"]
	}
	enter := func(company, answer string) (question, end map[string]any) {
		t.Helper()
		w.shown.Reset()
		w.startApp(t, "opencode", "key", company)
		question = w.waitForMore("keyQuestion", 1)
		w.typeLine(answer)
		<-w.done
		end, _ = w.last("ended")
		if strings.Contains(fmt.Sprint(w.lines()), "0123456789") {
			t.Error("the key is in a message")
		}
		return question, end
	}
	typed := func(key string) string { return `{"kind":"key","key":"` + key + `"}` }
	if got := state(); got != "missing" {
		t.Errorf("before: %v", got)
	}
	for company, wrong := range map[string]string{"openai": googleKey, "google": openAIKey} {
		question, end := enter(company, typed(wrong))
		if text := fmt.Sprint(question["text"]); question["saved"] != "missing" || strings.Contains(text, "replaces") || !strings.Contains(text, "Every run costs money") || end["reason"] != "badKey" {
			t.Errorf("%v %v", question, end)
		}
	}
	for answer, reason := range map[string]string{typed(""): "refused", typed(pretendKey): "badKey", `{"kind":"stop"}`: "stopped"} {
		if _, end := enter("openai", answer); end["reason"] != reason {
			t.Errorf("%v", end)
		}
	}
	if got := state(); got != "missing" {
		t.Errorf("something was saved: %v", got)
	}
	told := len(w.server.answers())
	if question, end := enter("openai", typed(openAIKey)); end["reason"] != "done" || !strings.Contains(fmt.Sprint(end["text"]), "doesn't ask OpenAI yet") || !strings.Contains(fmt.Sprint(question["text"]), "your API key of OpenAI") {
		t.Errorf("%v %v", question, end)
	}
	if len(w.server.answers()) == told {
		t.Error("the server heard nothing of it")
	}
	if got, err := w.runner.keyOf(t.Context(), prices.OpenAI); got != openAIKey || state() != "there" {
		t.Errorf("not saved: %v", err)
	}
	place.Broken = errors.New("locked")
	if got := w.runner.replaces(t.Context(), w.runner.forOpenCode(), api.KeyUnknown); !strings.Contains(got, "also if that is of another company") {
		t.Error(got)
	}
	if got := state(); got != "unknown" {
		t.Errorf("locked: %v", got)
	}
	place.Broken = nil
	question, end := enter("google", typed(googleKey))
	if text := fmt.Sprint(question["text"]); question["saved"] != "there" || !strings.HasPrefix(text, "A new key replaces the key of OpenAI that is saved now.") || len(text) > 1000 || end["reason"] != "done" {
		t.Errorf("%v %v", question, end)
	}
	if got, err := w.runner.keyOf(t.Context(), prices.Google); got != googleKey {
		t.Errorf("not replaced: %v", err)
	}
	if there := w.runner.hasKey(t.Context()); there != api.KeyMissing {
		t.Errorf("Claude Code got it: %v", there)
	}
	w.shown.Reset()
	w.startApp(t, "opencode", "key", "--delete")
	if reason, text := w.ending(); reason != "done" || !strings.Contains(text, "still works at Google") || state() != "missing" {
		t.Error(reason, text)
	}
	w.runner.otherKeys = nil
	if got := state(); got != "unsupported" {
		t.Errorf("without a place: %v", got)
	}
	w.runner.openCodeOn = false
	if got := state(); got != nil {
		t.Errorf("a runner without OpenCode says %v", got)
	}
	w.checkPrivate(t)
}

// The app hears about the choice only from a runner that may start OpenCode.
func TestTheAppHearsAboutOpenCode(t *testing.T) {
	t.Parallel()
	w := forApp(t)
	hears := func() any {
		t.Helper()
		w.shown.Reset()
		w.startApp(t, "check")
		if err := <-w.done; err != nil {
			t.Fatal(err)
		}
		tools, _ := w.last("tools")
		return tools["openCode"]
	}
	if now := hears(); now != nil {
		t.Errorf("%v", now)
	}
	w.runner.openCodeOn = true
	if now := fmt.Sprint(hears()); now != "map[address: model: state:none]" {
		t.Error(now)
	}
	write(t, w.runner.openCodeAIPath(), `{"address":"http://127.0.0.1:11434/v1","model":"coder"}`)
	if now := fmt.Sprint(hears()); now != "map[address:http://127.0.0.1:11434/v1 model:coder state:chosen]" {
		t.Error(now)
	}
	write(t, w.runner.openCodeAIPath(), `{`)
	if now := fmt.Sprint(hears()); now != "map[address: model: state:unreadable]" {
		t.Error(now)
	}
}

// While the computer is online, the page hears of a new choice without a click.
func TestTheServerHearsOfANewAIService(t *testing.T) {
	w, _ := openCodeProject(t)
	if err := w.runner.ForgetOpenCodeAI(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.run(t)
	state := func(want api.ToolState) {
		t.Helper()
		for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			all := w.server.answers()
			if len(all) > 0 && slices.ContainsFunc(all[len(all)-1].Tools, func(one api.ToolOnComputer) bool { return one.Tool == api.ToolOpenCode && one.State == want }) {
				return
			}
			if time.Since(start) > patient {
				t.Fatalf("not %s: %+v", want, all)
			}
		}
	}
	state(api.ToolFound)
	if err := w.runner.saveOpenCodeAI(t.Context(), aiService{"http://127.0.0.1:11434/v1", "coder"}); err != nil {
		t.Fatal(err)
	}
	state(api.ToolReady)
	w.goOffline()
}

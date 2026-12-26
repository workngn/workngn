package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOwnersHearWhenAIHelpFails(t *testing.T) {
	t.Parallel()
	ana, bo, acme, first := threadInAcme(t, "anthropic")
	agreed := bo.agreed(first)
	var choice struct{ ServiceID string }
	if err := json.Unmarshal([]byte(agreed), &choice); err != nil {
		t.Fatal(err)
	}
	one := acme + "/ai/services/" + choice.ServiceID
	role := acme + "/members/" + ana.members(acme)["Bo"].Id
	check := func(b *browser, want int, words string) {
		t.Helper()
		body := b.read("GET", acme+"/inbox", "")
		if strings.Count(body, `"kind":"ai_needs_owner"`) != want || !strings.Contains(body, words) || strings.Contains(body, "private detail") {
			t.Errorf("want %d notices with %q, got %s", want, words, body)
		}
	}
	fail := func(status int) {
		ana.fake.Reply = func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"error":{"type":"not_found_error","message":"private detail"}}`))
		}
	}
	ask := func() { bo.expect("POST", first+"/summary", agreed, 409, "ai_no_summary") }
	for _, status := range []int{429, 504, 500} {
		fail(status)
		ask()
		check(ana, 0, "")
	}
	fail(401)
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, "refused the key")
	check(ana, 0, "")

	// Hold the first request until the other one reaches the service too.
	var arrived atomic.Int32
	both := make(chan struct{})
	ana.fake.Read = func() {
		if arrived.Add(1) == 2 {
			close(both)
		}
		select {
		case <-time.After(5 * time.Second):
			t.Error("the requests didn't overlap")
		case <-both:
		}
	}
	channel, _, _ := strings.Cut(first, "/messages/")
	project := ana.createProject(acme, "APP", strings.TrimPrefix(channel, acme+"/channels/"))
	ana.turnOnDrafts(acme, choice.ServiceID)
	draft := ana.wantsDraft(first, project)
	reply := make(chan string, 1)
	go func() {
		got, err := ana.try("POST", first+"/draft", draft)
		if err != nil {
			t.Error(err)
		}
		reply <- got
	}()
	ask()
	if got := <-reply; !strings.HasPrefix(got, `409 {"code":"ai_no_draft"`) {
		t.Error(got)
	}
	ana.fake.Read = nil
	check(ana, 1, "Anthropic refused the key")
	check(bo, 0, "")
	ana.expect("PATCH", role, `{"role":"owner"}`, 200, "")
	ask()
	check(ana, 1, "Anthropic refused the key")
	check(bo, 1, "Anthropic refused the key")
	ana.expect("PATCH", role, `{"role":"member"}`, 200, "")
	check(bo, 0, "")
	ana.fake.Reply = nil
	bo.summary(first, "Anthropic")
	check(ana, 0, "")

	ana.fake.Models = []string{"small", "other"}
	// Another model is the repair for this one. A later problem is news again.
	fail(404)
	ask()
	check(ana, 1, "Choose another model")
	ana.expect("PUT", acme+"/ai/summaries", `{"serviceId":"`+choice.ServiceID+`","model":"other"}`, 204, "")
	ana.expect("PUT", acme+"/ai/drafts", `{"serviceId":"`+choice.ServiceID+`","model":"other"}`, 204, "")
	ana.fake.Reply = nil
	bo.summary(first, "Anthropic")
	check(ana, 0, "")
	fail(401)
	ask()
	check(ana, 1, "Anthropic refused the key")
	ana.fake.Reply = nil
	bo.summary(first, "Anthropic")
	check(ana, 0, "")

	ana.turnOnSummaries(acme, choice.ServiceID)
	fail(404)
	ask()
	check(ana, 1, "Choose another model")
	ana.fake.Reply = nil
	ana.expect("POST", one+"/test", `{"model":"small"}`, 200, `"works":true`)
	check(ana, 0, "")
	fail(403)
	ask()
	check(ana, 1, "Check there what the key may do")
	ana.expect("PUT", one, `{"key":"`+goodAIKey+`","paid":true}`, 200, "")
	check(ana, 0, "")
	fail(402)
	ask()
	check(ana, 1, "Check your account there")
	ana.expect("DELETE", one, "", 204, "")
	check(ana, 0, "")
}

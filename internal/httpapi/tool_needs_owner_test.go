package httpapi

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"workbench/internal/inbox"
)

// heard counts what a person's inbox says about tools, open and done.
func (b *browser) heard(acme string) (open, done int) {
	b.t.Helper()
	count := func(page string) (all int) {
		body := b.read("GET", acme+"/inbox"+page, "")
		all = strings.Count(body, `"kind":"`+inbox.ToolNeedsOwner+`"`)
		if all != strings.Count(body, "Sentry doesn't work until an owner of the workspace puts it right under Connected tools. Agents work without it.") || strings.Contains(body, "refused") {
			b.t.Errorf("other words: %s", body)
		}
		return all
	}
	return count(""), count("?done=true")
}

func (b *browser) hears(acme, when string, wantOpen, wantDone int) {
	b.t.Helper()
	if open, done := b.heard(acme); open != wantOpen || done != wantDone {
		b.t.Errorf("%s: %d open and %d done, want %d and %d", when, open, done, wantOpen, wantDone)
	}
}

func TestOwnersHearThatAToolNeedsThem(t *testing.T) {
	t.Parallel()
	c := newCallers(t)
	ana, bo, acme := c.ana, c.bo, c.acme
	bosRole := acme + "/members/" + ana.members(acme)["Bo"].Id
	bo.expect("PUT", c.mine(), `{"on":true}`, 200, "")
	c.starts(bo)
	c.opens(`"state":"ready"`)

	// Whoever checks the tool reads it right there.
	ana.tool.Key = "taken-back-there"
	ana.askTool("POST", c.one()+"/check", "", "200")
	ana.hears(acme, "after her own check", 0, 0)

	// A call and a start notice it at the same moment, more than once.
	c.calls(1, "list_errors", "until an owner of the workspace puts it right")
	ana.expect("GET", acme+"/runs/"+c.run+"/calls", "", 200, `"reason":"needs-owner"`)
	var all sync.WaitGroup
	for range 6 {
		all.Go(func() { c.opens(`"state":"needs-owner"`) })
	}
	all.Wait()
	ana.hears(acme, "after a call and six starts", 1, 0)
	bo.hears(acme, "a member", 0, 0)

	// A new owner hears it too, and nobody keeps it who isn't one any more. Nobody hears it again.
	ana.expect("PUT", acme+"/inbox/"+ana.inbox(acme).Items[0].Id+"/done", "", 204, "")
	ana.expect("PATCH", bosRole, `{"role":"owner"}`, 200, "")
	c.opens(`"state":"needs-owner"`)
	ana.hears(acme, "after she marked it as done", 0, 1)
	bo.hears(acme, "a new owner", 1, 0)
	ana.expect("PATCH", bosRole, `{"role":"member"}`, 200, "")
	bo.hears(acme, "a member again", 0, 0)

	// A tool that is only busy says nothing about the key.
	ana.tool.Reply = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }
	c.opens(`"state":"problem"`)
	ana.hears(acme, "while it's busy", 0, 1)
	ana.tool.Reply = nil

	ana.tool.Key = toolSecret
	c.opens(`"state":"ready"`)
	ana.hears(acme, "after it works", 0, 0)
	ana.tool.Reply = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }
	c.opens(`"state":"problem"`)
	ana.hears(acme, "only busy", 0, 0)
	ana.tool.Reply = nil

	// It's news again the next time. A new key ends it, and so does a check that works.
	ana.tool.Key = "taken-back-there"
	c.opens(`"state":"needs-owner"`)
	ana.hears(acme, "the next time", 1, 0)
	ana.tool.Key = toolSecret
	ana.askTool("POST", c.one()+"/check", "", "200")
	ana.hears(acme, "after a check that works", 0, 0)

	// So does taking the tool away. The run keeps it, but nobody can put it right any more.
	ana.tool.Key = "taken-back-there"
	c.opens(`"state":"needs-owner"`)
	ana.expect("DELETE", c.one(), "", 204, "")
	ana.hears(acme, "after it's gone", 0, 0)
	c.opens(`"state":"needs-owner"`)
	ana.hears(acme, "after a run asked the removed one", 0, 0)
}

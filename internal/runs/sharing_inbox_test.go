package runs

import (
	"testing"

	"workbench/internal/messages"
	"workbench/internal/tickets"
)

func TestSharingInbox(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.runs.rights = tickets.Rights{}
	ctx := t.Context()
	mail := messages.New(w.pool, w.log)
	check := func(text string) string {
		t.Helper()
		page, err := mail.Inbox(ctx, w.acme, w.ana, false, "")
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("expected just %q, got %+v, %v", text, page, err)
		}
		item := page.Items[0]
		if item.Kind != "agent_sharing" || item.About != w.claude || item.Text != text {
			t.Fatalf("expected %q for Claude, got %+v", text, item)
		}
		w.same("owner", w.told(w.bo))
		return item.ID
	}
	var first string
	for range 2 {
		if _, err := w.agents.Share(ctx, w.acme, w.bo, w.claude, w.ana); err != nil {
			t.Fatal(err)
		}
		id := check("Bo shared Claude with you")
		if first != "" && first != id {
			t.Fatal("sharing twice made a new item")
		}
		first = id
	}
	run := w.working()
	if _, err := w.agents.Unshare(ctx, w.acme, w.bo, w.claude, w.ana); err != nil {
		t.Fatal(err)
	}
	id := check("Bo stopped sharing Claude with you")
	w.check()
	w.end(run, Result{State: Stopped})
	page, err := mail.Inbox(ctx, w.acme, w.ana, false, "")
	if err != nil || len(page.Items) != 2 || page.Items[1].ID != id {
		t.Fatalf("expected both entries, got %+v, %v", page, err)
	}
	if item := page.Items[0]; item.Kind != tickets.RunEnded || item.About != aboutRun(run) || item.Text != "Claude isn't shared with you any more, so it was stopped on APP-1" {
		t.Errorf("wrong run entry: %+v", item)
	}
}

package runs

import (
	"errors"
	"testing"

	"workbench/internal/tickets"
)

func TestWaitingChain(t *testing.T) {
	ends := []tickets.Status{tickets.Done, tickets.Cancelled}
	for _, root := range ends {
		for _, left := range ends {
			for _, right := range ends {
				for _, first := range []string{"left", "right"} {
					t.Run(string(root)+"/"+string(left)+"/"+string(right)+"/"+first, func(t *testing.T) {
						waitingChain(t, root, left, right, first)
					})
				}
			}
		}
	}
	t.Run("archive", func(t *testing.T) {
		waitingChain(t, tickets.Done, tickets.Done, tickets.Cancelled, "archive")
	})
}

func waitingChain(t *testing.T, root, left, right tickets.Status, first string) {
	w := newWorld(t)
	ctx, service := t.Context(), w.withRuns()
	a, b, c, d := w.ticket(w.app), w.ticket(w.app), w.ticket(w.app), w.ticket(w.app)
	e, f, g := w.ticket(w.app), w.ticket(w.app), w.ticket(w.app)
	change := func(id string, changes tickets.Changes) {
		t.Helper()
		if _, err := service.Change(ctx, w.acme, id, w.ana, changes); err != nil {
			t.Fatal(err)
		}
	}
	move := func(id string, status tickets.Status) {
		t.Helper()
		change(id, tickets.Changes{Status: &status})
	}
	change(e, tickets.Changes{AssigneeID: &w.bo})
	change(g, tickets.Changes{AssigneeID: &w.ana})
	for _, pair := range [][2]string{{a, b}, {a, c}, {b, d}, {c, d}, {f, e}, {f, g}} {
		if _, err := service.AddLink(ctx, w.acme, pair[0], w.ana, tickets.Blocks, pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{b, c, d} {
		count := 1
		if id == d {
			count = 2
		}
		offer, err := w.runs.Preview(ctx, w.acme, w.ana, id, w.claude, "", nil)
		if err != nil || offer.Blocked == nil || len(offer.Blocked.By) != count {
			t.Fatalf("preview %s: %+v, %v", id, offer.Blocked, err)
		}
		change(id, tickets.Changes{AgentID: &w.claude, Yes: &offer.Yes, Seen: offer.Seen})
	}
	take := func(want string) Run {
		t.Helper()
		run, err := w.runs.Take(ctx, w.laptop, w.taking())
		if err != nil {
			t.Fatal(err)
		}
		if run == nil && want == "" {
			return Run{}
		}
		if run == nil || run.TicketID != want || run.Number != 1 || run.Stretch != 1 {
			t.Fatalf("wanted first start on %q, got %+v", want, run)
		}
		return *run
	}
	finish := func(run Run) {
		t.Helper()
		if ended, err := w.runs.End(ctx, w.laptop, run.ID, good); err != nil || ended.State != Finished {
			t.Fatalf("end: %+v, %v", ended, err)
		}
	}
	take("")
	move(a, root)
	working := take(b)
	move(a, tickets.Todo)
	w.check()
	w.expect(working, Working, "")
	if first == "archive" {
		move(c, tickets.Cancelled)
		list, err := w.runs.OfTicket(ctx, w.acme, w.ana, c)
		if err != nil || len(list) != 1 || list[0].State != Stopped || list[0].TakenAt != nil {
			t.Fatalf("cancelled before starting: %+v, %v", list, err)
		}
	}
	if _, err := service.RemoveLink(ctx, w.acme, f, w.bo, tickets.Blocks, e); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{e: false, g: true} {
		if blocked, err := tickets.Blocked(ctx, w.pool, w.acme, id); err != nil || blocked != want {
			t.Fatalf("after unlinking: blocked %v, want %v, error %v", blocked, want, err)
		}
	}
	if _, err := service.AddLink(ctx, w.acme, d, w.ana, tickets.Blocks, a); !errors.Is(err, tickets.ErrLoop) {
		t.Fatalf("loop: %v", err)
	}
	finish(working)
	take("")
	if first == "archive" {
		w.exec("UPDATE channels SET name = 'shop', archived_at = now() WHERE id = (SELECT home_channel_id FROM projects WHERE id = $1)", w.app)
		w.check()
		list, err := w.runs.OfTicket(ctx, w.acme, w.ana, d)
		if err != nil || len(list) != 1 || list[0].State != Stopped || list[0].Reason != ProjectArchived {
			t.Fatalf("after archive: %+v, %v", list, err)
		}
		take("")
		return
	}
	move(a, root)
	finish(take(c))
	take("")
	if first == "right" {
		b, c, left, right = c, b, right, left
	}
	move(b, left)
	take("")
	move(c, right)
	finish(take(d))
	w.check()
	take("")
	for _, id := range []string{b, c, d} {
		list, err := w.runs.OfTicket(ctx, w.acme, w.ana, id)
		if err != nil || len(list) != 1 || list[0].State != Finished {
			t.Fatalf("wanted one finished run, got %+v, %v", list, err)
		}
	}
}

package workspaces

import (
	"testing"

	"workbench/internal/events"
)

func TestInvitationEvents(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, pool := newService(t)
	ana := addUser(t, pool, "ana")
	acme := create(t, s, ana, "Acme")
	before, err := s.log.Last(ctx, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	signals, done := s.log.Subscribe(acme.ID)
	defer done()
	check := func(action string, changed bool) {
		t.Helper()
		list, err := s.log.After(ctx, acme.ID, before)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-signals:
			if !changed {
				t.Errorf("%s woke open pages", action)
			}
		default:
			if changed {
				t.Errorf("%s did not wake open pages", action)
			}
		}
		if changed {
			if len(list) != 1 || list[0] != (events.Event{Number: before + 1, Kind: events.MembersChanged}) {
				t.Errorf("%s: got %+v, want one member update", action, list)
			}
		} else if len(list) != 0 {
			t.Errorf("%s: unexpected updates %+v", action, list)
		}
		before += int64(len(list))
	}

	link, _ := invite(t, s, acme, ana)
	check("create", true)
	for i := range 2 {
		if err := s.CancelInvitation(ctx, acme, ana, link.ID); err != nil {
			t.Fatal(err)
		}
		check("cancel", i == 0)
	}
}

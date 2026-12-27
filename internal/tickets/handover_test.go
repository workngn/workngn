package tickets_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/inbox"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestNewOwnerReassignsAnAgentTicket(t *testing.T) {
	s := setUp(t)
	ctx := t.Context()
	places := workspaces.New(s.pool, s.log)
	ws := workspaces.Workspace{ID: s.acme, Role: workspaces.Owner}
	var agent string
	err := s.pool.QueryRow(ctx, `WITH computer AS (
		INSERT INTO computers (workspace_id,user_id,name,system,version,key_hash)
		VALUES ($1,$2,'laptop','-','-','k') RETURNING id)
		INSERT INTO agents (id,workspace_id,owner_id,computer_id,name,instructions)
		SELECT gen_random_uuid(),$1,$2,id,'Scout','' FROM computer RETURNING id::text`, s.acme, s.ana).Scan(&agent)
	if err != nil {
		t.Fatal(err)
	}
	ticket := s.create(t, s.ana, "Check the order")
	s.change(t, s.ana, ticket.ID, tickets.Changes{Status: to(tickets.Backlog)})
	s.change(t, s.ana, ticket.ID, tickets.Changes{AgentID: &agent})
	if _, err := places.ChangeRole(ctx, ws, s.ana, s.bo, workspaces.Owner); err != nil {
		t.Fatal(err)
	}
	if err := places.Remove(ctx, ws, s.ana, s.ana); err != nil {
		t.Fatal(err)
	}
	if err := places.Remove(ctx, ws, s.bo, s.bo); !errors.Is(err, workspaces.ErrLastOwner) {
		t.Fatalf("Bo could leave or got the wrong error: %v", err)
	}
	page, err := s.messages.Inbox(ctx, s.acme, s.bo, false, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Kind != "member_left" || page.Items[0].About != s.ana {
		t.Fatalf("expected one notice about Ana, got %+v, %v", page, err)
	}
	open, err := s.LeftOpen(ctx, s.acme, s.bo, s.ana)
	if err != nil || len(open) != 1 || open[0].ID != ticket.ID || open[0].AgentID != agent {
		t.Fatalf("expected Scout's ticket, got %+v, %v", open, err)
	}
	s.give(t, s.bo, ticket.ID, s.bo)
	if open, err = s.LeftOpen(ctx, s.acme, s.bo, s.ana); err != nil || len(open) != 0 {
		t.Fatalf("ticket still needs reassignment: %+v, %v", open, err)
	}
}

func TestNewOwnerHearsWhatStillWaitsForAnOwner(t *testing.T) {
	s := setUp(t)
	ctx := t.Context()
	places := workspaces.New(s.pool, s.log)
	ws := workspaces.Workspace{ID: s.acme, Role: workspaces.Owner}
	save := func(change func(tx pgx.Tx) error) {
		t.Helper()
		if err := s.log.Save(ctx, s.acme, change); err != nil {
			t.Fatal(err)
		}
	}
	about := func(person string) (found []string) {
		t.Helper()
		page, err := s.messages.Inbox(ctx, s.acme, person, false, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			found = append(found, item.Kind+" "+item.About)
		}
		slices.Sort(found)
		return found
	}
	role := func(role workspaces.Role) {
		t.Helper()
		if _, err := places.ChangeRole(ctx, ws, s.ana, s.bo, role); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"broken", "repaired"} {
		save(func(tx pgx.Tx) error { return inbox.AddForOwners(ctx, tx, s.acme, inbox.ToolNeedsOwner, id, id) })
	}
	save(func(tx pgx.Tx) error { return inbox.AddForOwners(ctx, tx, s.acme, inbox.AINeedsOwner, "service", "x") })
	save(func(tx pgx.Tx) error { return inbox.EndForAll(ctx, tx, s.acme, inbox.ToolNeedsOwner, "repaired") })
	if got := about(s.bo); len(got) != 0 {
		t.Fatalf("a member reads %v", got)
	}
	want := []string{"ai_needs_owner service", "tool_needs_owner broken"}
	role(workspaces.Owner)
	role(workspaces.Owner) // again changes nothing
	if got := about(s.bo); !slices.Equal(got, want) {
		t.Fatalf("the new owner reads %v", got)
	}
	role(workspaces.Member)
	if got := about(s.bo); len(got) != 0 {
		t.Fatalf("a member again, but reads %v", got)
	}
	role(workspaces.Owner)
	if err := places.Remove(ctx, ws, s.ana, s.ana); err != nil {
		t.Fatal(err)
	}
	save(func(tx pgx.Tx) error {
		return inbox.AddForOwners(ctx, tx, s.acme, inbox.ToolNeedsOwner, "broken", "broken")
	})
	if got := about(s.bo); !slices.Equal(got, want) {
		t.Fatalf("after Ana left, the owner reads %v", got)
	}
}

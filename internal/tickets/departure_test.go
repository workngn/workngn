package tickets_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/inbox"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestDepartureInbox(t *testing.T) {
	s := setUp(t)
	ticket := s.create(t, s.ana, "Check the result")
	s.give(t, s.ana, ticket.ID, s.bo)
	if err := workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme}, s.bo, s.bo); err != nil {
		t.Fatal(err)
	}
	page, err := s.messages.Inbox(t.Context(), s.acme, s.ana, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].About != s.bo {
		t.Fatalf("want one entry for Bo, got %+v", page.Items)
	}
}

func TestDepartureAcrossProjects(t *testing.T) {
	ctx := t.Context()
	s := setUp(t)
	places := workspaces.New(s.pool, s.log)
	ws := workspaces.Workspace{ID: s.acme, Role: workspaces.Owner}
	join := func(person string) {
		t.Helper()
		_, code, err := places.Invite(ctx, ws, s.ana, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := places.Join(ctx, code, person); err != nil {
			t.Fatal(err)
		}
	}
	join(s.cy)
	if _, err := places.ChangeRole(ctx, ws, s.ana, s.cy, workspaces.Owner); err != nil {
		t.Fatal(err)
	}
	first := s.create(t, s.ana, "Private")
	s.give(t, s.ana, first.ID, s.bo)
	s.makePrivate(t, s.app)
	project, err := s.projects.Create(ctx, s.acme, s.ana, newID(), "Shop", "SHOP", s.general(t))
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.Create(ctx, s.acme, s.ana, project.ID, newID(), "Review", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var agent string
	err = s.pool.QueryRow(ctx, `WITH computer AS (
 INSERT INTO computers (workspace_id,user_id,name,system,version,key_hash) VALUES ($1,$2,'laptop','-','-','k') RETURNING id)
 INSERT INTO agents (id,workspace_id,owner_id,computer_id,name,instructions)
 SELECT gen_random_uuid(),$1,$2,id,'Helper','' FROM computer RETURNING id::text`, s.acme, s.bo).Scan(&agent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, "UPDATE tickets SET agent_id=$1,status='in_review' WHERE id=$2", agent, review.ID); err != nil {
		t.Fatal(err)
	}
	check := func(viewer string, ids ...string) {
		t.Helper()
		got, err := s.LeftOpen(ctx, s.acme, viewer, s.bo)
		if err != nil || len(got) != len(ids) {
			t.Fatalf("want %v, got %+v, %v", ids, got, err)
		}
		for i, id := range ids {
			if got[i].ID != id {
				t.Fatalf("wrong ticket at %d: %+v", i, got)
			}
		}
	}
	check(s.ana)
	if err := places.Remove(ctx, ws, s.bo, s.bo); err != nil {
		t.Fatal(err)
	}
	check(s.ana, review.ID, first.ID)
	check(s.cy, review.ID)
	line := func(viewer, want string) {
		t.Helper()
		page, err := s.messages.Inbox(ctx, s.acme, viewer, false, "")
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("%+v %v", page, err)
		}
		item := &page.Items[0].Item
		if err := s.WithTitles(ctx, s.acme, viewer, []*inbox.Item{item}); err != nil || item.Text != want || item.About != s.bo {
			t.Fatalf("%+v %v", item, err)
		}
	}
	line(s.ana, "bo left. 2 open tickets need somebody else")
	line(s.cy, "bo left. 1 open ticket needs somebody else")
	s.give(t, s.ana, first.ID, s.ana)
	check(s.ana, review.ID)
	line(s.ana, "bo left. 1 open ticket needs somebody else")
	join(s.bo)
	check(s.ana, review.ID)
	if _, err := agents.New(s.pool, s.log, nil).Restore(ctx, s.acme, s.bo, agent); err != nil {
		t.Fatal(err)
	}
	check(s.ana)
}

func TestDepartureWithoutNews(t *testing.T) {
	for _, self := range []bool{true, false} {
		s := setUp(t)
		by := s.ana
		ticket := s.create(t, s.ana, "One")
		s.give(t, s.ana, ticket.ID, s.bo)
		want := 1
		if self {
			by = s.bo
			want = 0
			s.change(t, s.ana, ticket.ID, tickets.Changes{Status: to(tickets.Done)})
		}
		if err := workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme}, by, s.bo); err != nil {
			t.Fatal(err)
		}
		list, err := s.LeftOpen(t.Context(), s.acme, s.ana, s.bo)
		if err != nil || len(list) != want {
			t.Fatalf("%+v %v", list, err)
		}
		page, err := s.messages.Inbox(t.Context(), s.acme, s.ana, false, "")
		if err != nil || len(page.Items) != 0 {
			t.Fatalf("%+v %v", page, err)
		}
	}
}

// Nobody can give a ticket of an archived project to somebody else.
func TestDepartureArchivedProject(t *testing.T) {
	s := setUp(t)
	ticket := s.create(t, s.ana, "One")
	s.give(t, s.ana, ticket.ID, s.bo)
	if _, err := s.channels.Archive(t.Context(), s.acme, s.app, s.ana); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme}, s.bo, s.bo); err != nil {
		t.Fatal(err)
	}
	if list, err := s.LeftOpen(t.Context(), s.acme, s.ana, s.bo); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	if page, err := s.messages.Inbox(t.Context(), s.acme, s.ana, false, ""); err != nil || len(page.Items) != 0 {
		t.Errorf("%+v %v", page, err)
	}
}

// Whoever deletes their account leaves too, and the owners don't read the name.
func TestDepartureWithTheAccount(t *testing.T) {
	s := setUp(t)
	ticket := s.create(t, s.ana, "One")
	s.give(t, s.ana, ticket.ID, s.bo)
	if err := workspaces.New(s.pool, s.log).DeletePerson(t.Context(), nil, func(pgx.Tx) (accounts.Leaver, error) {
		return accounts.Leaver{ID: s.bo, Names: []string{"bo"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	page, err := s.messages.Inbox(t.Context(), s.acme, s.ana, false, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].About != s.bo || page.Items[0].Text != accounts.DeletedName+" left." {
		t.Fatalf("%+v %v", page.Items, err)
	}
	if list, err := s.LeftOpen(t.Context(), s.acme, s.ana, s.bo); err != nil || len(list) != 1 {
		t.Errorf("%+v %v", list, err)
	}
}

func TestDepartureHiddenThread(t *testing.T) {
	ctx := t.Context()
	s := setUp(t)
	places := workspaces.New(s.pool, s.log)
	ws := workspaces.Workspace{ID: s.acme, Role: workspaces.Owner}
	_, code, err := places.Invite(ctx, ws, s.ana, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := places.Join(ctx, code, s.cy); err != nil {
		t.Fatal(err)
	}
	if _, err := places.ChangeRole(ctx, ws, s.ana, s.cy, workspaces.Owner); err != nil {
		t.Fatal(err)
	}
	project, _ := s.open(t)
	ticket, err := s.from(t, s.ana, project, s.say(t, s.app, s.ana, "Private thread"))
	if err != nil {
		t.Fatal(err)
	}
	s.give(t, s.ana, ticket.ID, s.bo)
	s.makePrivate(t, s.app)
	if err := places.Remove(ctx, ws, s.bo, s.bo); err != nil {
		t.Fatal(err)
	}
	page, err := s.messages.Inbox(ctx, s.acme, s.cy, false, "")
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("Cy's inbox: %+v %v", page, err)
	}
	if list, err := s.LeftOpen(ctx, s.acme, s.cy, s.bo); err != nil || len(list) != 0 {
		t.Fatalf("Cy's tickets: %+v %v", list, err)
	}
	if list, err := s.LeftOpen(ctx, s.acme, s.ana, s.bo); err != nil || len(list) != 1 {
		t.Fatalf("Ana's tickets: %+v %v", list, err)
	}
	_, code, err = places.Invite(ctx, ws, s.ana, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := places.Join(ctx, code, s.bo); err != nil {
		t.Fatal(err)
	}
	if list, err := s.LeftOpen(ctx, s.acme, s.ana, s.bo); err != nil || len(list) != 0 {
		t.Fatalf("after Bo returns: %+v %v", list, err)
	}
}

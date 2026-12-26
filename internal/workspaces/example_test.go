package workspaces

import (
	"errors"
	"maps"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seen is the example that someone sees, in the list and behind the access check.
func seen(t *testing.T, service *Service, workspaceID, user string) Example {
	t.Helper()
	found, err := service.Access(t.Context(), workspaceID, user)
	if err != nil {
		t.Fatal(err)
	}
	list, err := service.List(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range list {
		if one.ID == workspaceID && one != found {
			t.Errorf("the list says %+v, the check %+v", one, found)
		}
	}
	return found.Example
}

func TestOnlyWhoMadeTheWorkspaceHasAnExample(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	if acme.Example != ExampleOpen || seen(t, service, acme.ID, ana) != ExampleOpen {
		t.Error("Ana has no example")
	}
	// Bo has none, also as an owner. He can't change or remove hers.
	for _, role := range []Role{Member, Owner} {
		if _, err := service.ChangeRole(t.Context(), acme, ana, bo, role); err != nil {
			t.Fatal(err)
		}
		if got := seen(t, service, acme.ID, bo); got != "" {
			t.Errorf("Bo as %s sees %q", role, got)
		}
		if err := service.DecideExample(t.Context(), acme.ID, bo, ExampleAccepted); !errors.Is(err, ErrNoExample) {
			t.Errorf("Bo as %s decided: %v", role, err)
		}
		if err := service.RemoveExample(t.Context(), acme.ID, bo); err != nil {
			t.Error(err)
		}
		if got := seen(t, service, acme.ID, ana); got != ExampleOpen {
			t.Errorf("after Bo as %s, Ana sees %q", role, got)
		}
	}
	for _, decision := range []Example{ExampleSentBack, ExampleAccepted} {
		if err := service.DecideExample(t.Context(), acme.ID, ana, decision); err != nil || seen(t, service, acme.ID, ana) != decision {
			t.Errorf("%s: %v", decision, err)
		}
	}
	if renamed, err := service.Rename(t.Context(), acme, ana, "Acme 2"); err != nil || renamed.Example != acme.Example {
		t.Errorf("a new name changed the example: %+v %v", renamed, err)
	}
}

func TestRemovingAnExampleTouchesNothingElse(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme, other := create(t, service, ana, "Acme"), create(t, service, ana, "Other")
	bos := create(t, service, bo, "Bo's")
	addMember(t, pool, bos.ID, ana)
	before := lines(t, pool)
	for range 2 { // the second time, it's gone already
		if err := service.RemoveExample(t.Context(), acme.ID, ana); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.RemoveExample(t.Context(), bos.ID, ana); err != nil { // she only belongs to this one
		t.Fatal(err)
	}
	after := lines(t, pool)
	before["examples"]--
	if !maps.Equal(before, after) {
		t.Errorf("before, without one example: %v\nafter: %v", before, after)
	}
	if seen(t, service, acme.ID, ana) != "" || seen(t, service, other.ID, ana) != ExampleOpen || seen(t, service, bos.ID, bo) != ExampleOpen {
		t.Error("the wrong example is gone")
	}
	if err := service.DecideExample(t.Context(), acme.ID, ana, ExampleAccepted); !errors.Is(err, ErrNoExample) {
		t.Errorf("a decision brought it back: %v", err)
	}
}

// Real work isn't linked to an example anywhere, and none is made for one. So nothing can take it along,
// and no list can show it. Whoever adds such a link has to think about both.
func TestNothingBelongsToAnExample(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	var links int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_constraint WHERE confrelid = 'examples'::regclass").Scan(&links); err != nil || links != 0 {
		t.Errorf("%d tables point to an example: %v", links, err)
	}
	create(t, service, addUser(t, pool, "ana"), "Acme")
	for table, count := range lines(t, pool) {
		switch table {
		case "projects", "tickets", "messages", "runs", "agents", "computers":
			if count != 0 {
				t.Errorf("a new workspace has %d %s", count, table)
			}
		}
	}
}

// lines counts the lines of every table.
func lines(t *testing.T, pool *pgxpool.Pool) map[string]int {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT c.relname, (xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM %I', c.relname), false, true, '')))[1]::text::int
		FROM pg_class AS c WHERE c.relkind IN ('r', 'p') AND c.relnamespace = 'public'::regnamespace`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var table string
		var count int
		if err := rows.Scan(&table, &count); err != nil {
			t.Fatal(err)
		}
		counts[table] = count
	}
	if rows.Err() != nil || len(counts) < 20 {
		t.Fatalf("%d tables, %v", len(counts), rows.Err())
	}
	return counts
}

package workspaces

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
)

const nobody = "00000000-0000-0000-0000-000000000000"

func TestCreateAndList(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")

	if list, err := service.List(t.Context(), ana); err != nil || len(list) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, name := range []string{" zebra ", "Acme"} {
		created, err := service.Create(t.Context(), ana, name)
		if err != nil || created.ID == "" || created.Name != strings.TrimSpace(name) || created.Role != Owner {
			t.Fatalf("%+v %v", created, err)
		}
	}
	list, err := service.List(t.Context(), ana)
	if err != nil || len(list) != 2 || list[0].Name != "Acme" || list[1].Name != "zebra" || list[0].Role != Owner {
		t.Fatalf("%+v %v", list, err)
	}
	if list, err := service.List(t.Context(), bo); err != nil || len(list) != 0 {
		t.Fatalf("someone else sees %+v %v", list, err)
	}
}

func TestNamesAreChecked(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "ana")
	acme, err := service.Create(t.Context(), ana, strings.Repeat("é", 80))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "  ", strings.Repeat("a", 81), "a\x00b", "a\nb", "\u200b", "\u3164", "\u2800"} {
		if _, err := service.Create(t.Context(), ana, name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("create %q: err=%v", name, err)
		}
		if _, err := service.Rename(t.Context(), acme, ana, name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("rename %q: err=%v", name, err)
		}
	}
	if list, _ := service.List(t.Context(), ana); len(list) != 1 || list[0] != acme {
		t.Errorf("a refused name changed something: %+v", list)
	}
}

func TestAccess(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "cy")
	acme, err := service.Create(t.Context(), ana, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	other, err := service.Create(t.Context(), cy, "Other")
	if err != nil {
		t.Fatal(err)
	}
	addMember(t, pool, acme.ID, bo)

	for user, role := range map[string]Role{ana: Owner, bo: Member} {
		if got, err := service.Access(t.Context(), acme.ID, user); err != nil || got.ID != acme.ID || got.Name != "Acme" || got.Role != role {
			t.Errorf("%+v %v, want role %s", got, err, role)
		}
	}
	for name, try := range map[string][2]string{
		"owner of another workspace": {acme.ID, cy},
		"the other way round":        {other.ID, ana},
		"no such workspace":          {nobody, ana},
		"no such person":             {acme.ID, nobody},
		"not an ID":                  {"acme' OR true --", ana},
		"empty":                      {"", ana},
	} {
		if got, err := service.Access(t.Context(), try[0], try[1]); !errors.Is(err, ErrNotFound) || got != (Workspace{}) {
			t.Errorf("%s: %+v %v, want ErrNotFound", name, got, err)
		}
	}

	if _, err := pool.Exec(t.Context(), "UPDATE members SET removed_at = now() WHERE user_id = $1", bo); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Access(t.Context(), acme.ID, bo); !errors.Is(err, ErrNotFound) {
		t.Errorf("after removal: err=%v, want ErrNotFound", err)
	}
	if list, err := service.List(t.Context(), bo); err != nil || len(list) != 0 {
		t.Errorf("after removal the list still shows %+v %v", list, err)
	}
}

func TestOnlyOwnersRename(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme, err := service.Create(t.Context(), ana, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Create(t.Context(), ana, "Second")
	if err != nil {
		t.Fatal(err)
	}
	addMember(t, pool, acme.ID, bo)
	asMember, err := service.Access(t.Context(), acme.ID, bo)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Rename(t.Context(), asMember, bo, "Bo's"); !errors.Is(err, ErrOwnersOnly) {
		t.Errorf("err=%v, want ErrOwnersOnly", err)
	}
	if got, err := service.Rename(t.Context(), acme, ana, " Acme Ltd "); err != nil || got != (Workspace{ID: acme.ID, Name: "Acme Ltd", Role: Owner, Example: ExampleOpen}) {
		t.Errorf("%+v %v", got, err)
	}
	list, err := service.List(t.Context(), ana)
	if err != nil || len(list) != 2 || list[0].Name != "Acme Ltd" || list[1] != second {
		t.Errorf("%+v %v", list, err)
	}
}

func newService(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return New(pool, events.New(pool)), pool
}

func addUser(t *testing.T, pool *pgxpool.Pool, name string) (id string) {
	t.Helper()
	err := pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addMember(t *testing.T, pool *pgxpool.Pool, workspace, user string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", workspace, user); err != nil {
		t.Fatal(err)
	}
}

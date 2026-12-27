package httpapi_test

import (
	"errors"
	"strings"
	"testing"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/names"
	"workbench/internal/projects"
	"workbench/internal/visible"
	"workbench/internal/workspaces"
)

// Empty results mean refusal. Keep the order in web/src/nameEverywhere.test.ts.
var examples = []struct{ typed, name, label string }{
	{"", "", ""},
	{" \u00a0 ", "", ""},
	{"  Ink  ", "Ink", "Ink"},
	{strings.Repeat("🙂", 80), strings.Repeat("🙂", 80), ""},
	{strings.Repeat("🙂", 81), "", ""},
	{"a\nb", "", ""},
	{"\u0085Ink\t", "Ink", "Ink"},
	{"👩‍💻", "👩‍💻", "👩‍💻"},
	{"é", "é", "é"},
	{"e\u0301", "e\u0301", "e\u0301"},
	{"\u0301", "", ""},
	{"\u2800", "", ""},
	{"\U00016fe4", "", ""},
	{"\u3164", "", ""},
	{"مرحبا", "مرحبا", "مرحبا"},
	{"a\u200b\u202eb", "a\u200b\u202eb", "a\u200b\u202eb"},
	{"\u200b\ufeff", "", ""},
	{strings.Repeat("x", 30), strings.Repeat("x", 30), strings.Repeat("x", 30)},
	{strings.Repeat("x", 31), strings.Repeat("x", 31), ""},
	{"a\x00b", "", ""},
}

func TestNameRules(t *testing.T) {
	for _, e := range examples {
		if got, ok := names.Clean(e.typed); got != e.name || ok != (e.name != "") {
			t.Errorf("name %+q: %q, %v", e.typed, got, ok)
		}
		if got, ok := names.CleanLine(e.typed, 30); got != e.label || ok != (e.label != "") {
			t.Errorf("label %+q: %q, %v", e.typed, got, ok)
		}
	}
	for _, r := range "\u2800\ufffc\U0001d159\U00013441\U00013442\U00016fe4" {
		if names.Visible(string(r)) || visible.FileName(string(r)) != "" || visible.Text(string(r)) != "" {
			t.Errorf("%U looks blank", r)
		}
	}
	if members.CleanID("bad") != "" || members.CleanID("AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA") != "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa" {
		t.Error("member ID was not cleaned")
	}
}

// Exercise the actual edit paths, including their separate refusal messages.
func TestNamesEverywhere(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.Pooled(dbtest.Ready(t, database.Migrate)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	log := events.New(pool)
	people := accounts.New(pool, true)
	spaces := workspaces.New(pool, log)
	bots := agents.New(pool, log, computers.New(pool, log, people))
	plans := projects.New(pool, log)
	var person accounts.Account
	must(pool.QueryRow(ctx, "INSERT INTO users (name, email, password_hash) VALUES ('Ink','ink@example.com','-') RETURNING id::text").Scan(&person.ID))
	user := person.ID
	space, err := spaces.Create(ctx, user, "Studio")
	must(err)
	id := space.ID
	home, err := channels.New(pool, log).Create(ctx, id, user, "studio")
	must(err)
	project, err := plans.Create(ctx, id, user, "10000000-0000-4000-8000-000000000001", "Book", "BK", home.ID)
	must(err)
	label, err := plans.CreateLabel(ctx, id, project.ID, user, "10000000-0000-4000-8000-000000000002", "Draft", "blue")
	must(err)
	var computer string
	must(pool.QueryRow(ctx, `INSERT INTO computers (workspace_id,user_id,name,system,version,key_hash)
 VALUES ($1,$2,'Laptop','macOS','1',uuid_send(gen_random_uuid())) RETURNING id::text`, id, user).Scan(&computer))
	bot, err := bots.Create(ctx, id, user, agents.Details{ID: "10000000-0000-4000-8000-000000000003", Name: "Writer", ComputerID: computer})
	must(err)

	// A saved name can still be found, read unchanged and replaced.
	const old = "\u2800"
	_, err = pool.Exec(ctx, "UPDATE projects SET name=$1 WHERE id=$2", old, project.ID)
	must(err)
	found, err := projects.Find(ctx, pool, id, project.ID, user)
	must(err)
	if found.Name != old {
		t.Fatalf("old name: %+q", found.Name)
	}
	_, err = plans.Change(ctx, id, project.ID, user, projects.Changes{Name: &project.Name, NameFrom: &found.Name})
	must(err)

	for _, e := range examples {
		check := func(kind, got, want string, err, refusal error) {
			t.Helper()
			if want == "" {
				if !errors.Is(err, refusal) {
					t.Errorf("%s %+q: want %v, got %v", kind, e.typed, refusal, err)
				}
			} else if err != nil || got != want {
				t.Errorf("%s %+q: got %+q, %v, want %+q", kind, e.typed, got, err, want)
			}
		}
		account, err := people.ChangeName(ctx, person, e.typed, log)
		check("person", account.Name, e.name, err, accounts.InvalidError{Message: "The name needs a visible character, and at most 80 in all."})
		workspace, err := spaces.Rename(ctx, space, user, e.typed)
		check("workspace", workspace.Name, e.name, err, workspaces.ErrInvalidName)
		p, err := plans.Change(ctx, id, project.ID, user, projects.Changes{Name: &e.typed})
		check("project", p.Name, e.name, err, projects.ErrInvalidName)
		a, err := bots.Change(ctx, id, user, bot.ID, agents.Change{Name: &agents.Edit{From: bot.Name, To: e.typed}})
		check("agent", a.Name, e.name, err, agents.ErrInvalidName)
		if err == nil {
			bot = a
		}
		l, err := plans.ChangeLabel(ctx, id, project.ID, user, label.ID, projects.LabelChanges{Name: &e.typed})
		check("label", l.Name, e.label, err, projects.ErrInvalidLabelName)
	}
}

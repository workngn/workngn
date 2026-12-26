package backup

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/workspaces"
)

// changedOnPurpose names what a change of the database removes or rewrites in data from a released version, as "table" or
// "table.column", with the reason. Everything else stays as it is.
var changedOnPurpose = map[string]string{}

// People go from any released version to today's in one step. The version in the name of each file has written it.
// docs/release.md says how the next one is made.
func TestBackupsOfReleasedVersions(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("testdata/released/*.tar")
	if err != nil || len(names) == 0 {
		t.Fatalf("there is no backup of a released version: %v", err)
	}
	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			copied, err := os.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			defer copied.Close()
			fresh := emptyPlace(t)
			report, err := Restore(t.Context(), fresh.address, fresh.folder, copied)
			fresh.check(err)
			if report.Files == 0 || report.Missing != 0 {
				t.Errorf("restored %+v", report)
			}
			before := fresh.tables()
			fresh.check(database.Migrate(t.Context(), fresh.address))
			after := fresh.tables()
			for name, table := range before {
				table.expectIn(t, name, after)
			}
			fresh.open()
			fresh.check(database.CheckVersion(t.Context(), fresh.db))
			fresh.goOn()
		})
	}
}

// goOn is what Ana does on the day after the update.
func (p *place) goOn() {
	ctx := p.t.Context()
	// It's written out, because the files keep it when the other tests take another one.
	ana, _, err := p.people.SignIn(ctx, "ana@example.com", "correct horse battery", "127.0.0.1")
	p.check(err)
	log := events.New(p.db)
	spaces, err := workspaces.New(p.db, log).List(ctx, ana.ID)
	p.check(err)
	rooms, err := channels.New(p.db, log).List(ctx, spaces[0].ID, ana.ID)
	p.check(err)
	general := slices.IndexFunc(rooms, func(room channels.Channel) bool { return room.General })
	p.ana, p.workspace, p.channel = ana.ID, spaces[0].ID, rooms[general].ID
	var fileID string
	p.check(p.db.QueryRow(ctx, "SELECT f.id::text FROM files f JOIN messages m ON m.id = f.message_id WHERE m.text = 'the plan'").Scan(&fileID))
	_, file, err := p.uploads.Open(ctx, p.workspace, p.ana, fileID)
	p.check(err)
	defer file.Close()
	if text, err := io.ReadAll(file); err != nil || string(text) != "the plan as text" {
		p.t.Errorf("Ana's file says %q: %v", text, err)
	}
	old, err := p.chat.List(ctx, p.workspace, p.channel, p.ana, 0)
	p.check(err)
	p.say("after the update", "a new file")
	now, err := p.chat.List(ctx, p.workspace, p.channel, p.ana, 0)
	p.check(err)
	last, sent := old.Messages[len(old.Messages)-1], now.Messages[len(now.Messages)-1]
	if sent.Text != "after the update" || len(sent.Files) != 1 || sent.Number <= last.Number {
		p.t.Errorf("after %+v came %+v", last, sent)
	}
}

type table struct {
	columns []string
	lines   []map[string]json.RawMessage
}

// tables reads everything, except for columns that Postgres works out by itself.
func (p *place) tables() map[string]table {
	p.t.Helper()
	ctx := p.t.Context()
	conn := dbtest.Connect(p.t, p.address)
	defer conn.Close(context.Background())
	rows, _ := conn.Query(ctx, `
		SELECT table_name::text, array_agg(column_name::text) FROM information_schema.columns JOIN information_schema.tables USING (table_schema, table_name)
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND is_generated = 'NEVER' GROUP BY 1`)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		Name    string
		Columns []string
	}])
	p.check(err)
	all := map[string]table{}
	for _, one := range found {
		rows, _ := conn.Query(ctx, "SELECT to_jsonb(t) FROM "+pgx.Identifier{one.Name}.Sanitize()+" AS t")
		lines, err := pgx.CollectRows(rows, pgx.RowTo[map[string]json.RawMessage])
		p.check(err)
		all[one.Name] = table{one.Columns, lines}
	}
	return all
}

// expectIn wants each line of an old table in the new one. More lines and more columns are fine.
func (old table) expectIn(t *testing.T, name string, tables map[string]table) {
	if changedOnPurpose[name] != "" {
		return
	}
	now, ok := tables[name]
	if !ok {
		t.Errorf("the table %s is gone", name)
		return
	}
	var same []string
	for _, column := range old.columns {
		if changedOnPurpose[name+"."+column] != "" {
			continue
		}
		if !slices.Contains(now.columns, column) {
			t.Errorf("the column %s.%s is gone", name, column)
			continue
		}
		same = append(same, column)
	}
	left := map[string]int{}
	for _, line := range now.lines {
		left[only(line, same)]++
	}
	for _, line := range old.lines {
		text := only(line, same)
		if left[text]--; left[text] < 0 {
			t.Errorf("a line of %s is lost or different: %.500s", name, text)
		}
	}
}

func only(line map[string]json.RawMessage, columns []string) string {
	kept := map[string]json.RawMessage{}
	for _, column := range columns {
		kept[column] = line[column]
	}
	text, _ := json.Marshal(kept) // it comes from JSON
	return string(text)
}

package channels_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/channels"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/workspaces"
)

func TestEveryoneIsInGeneral(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for _, person := range []string{s.ana, s.bo} { // Ana created the workspace, and Bo used a link
		list := s.list(t, person)
		if len(list) != 1 || list[0].Name != "general" || !list[0].Joined || !list[0].General || list[0].Archived {
			t.Fatalf("%+v", list)
		}
	}
	general := s.list(t, s.ana)[0].ID
	for name, try := range map[string]func() (channels.Channel, error){
		"leave":   func() (channels.Channel, error) { return s.Leave(t.Context(), s.acme, general, s.ana) },
		"archive": func() (channels.Channel, error) { return s.Archive(t.Context(), s.acme, general, s.ana) },
		"rename":  func() (channels.Channel, error) { return s.Rename(t.Context(), s.acme, general, s.ana, "x") },
	} {
		if _, err := try(); !errors.Is(err, channels.ErrGeneral) {
			t.Errorf("%s: err=%v, want ErrGeneral", name, err)
		}
	}
	if list := s.list(t, s.ana); len(list) != 1 || list[0].Name != "general" || !list[0].Joined || list[0].Archived {
		t.Errorf("#general changed: %+v", list)
	}
}

func TestChannelNames(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for given, want := range map[string]string{
		" #Web App ":            "web-app",
		"été_2027":              "été_2027",
		"日本語":                   "日本語",
		strings.Repeat("É", 80): strings.Repeat("é", 80),
	} {
		if got, err := s.Create(t.Context(), s.acme, s.ana, given); err != nil || got.Name != want || !got.Joined {
			t.Errorf("%q became %+v %v, want %q", given, got, err, want)
		}
	}
	for _, bad := range []string{"", " ", "#", "a/b", "a.b", "<b>", "a\x00b", "a\nb", "😀", "\u3164", "#\uffa0", "\u0301", strings.Repeat("a", 81)} {
		if _, err := s.Create(t.Context(), s.acme, s.ana, bad); !errors.Is(err, channels.ErrInvalidName) {
			t.Errorf("%q: err=%v, want ErrInvalidName", bad, err)
		}
	}
	app := s.create(t, "app")
	for _, taken := range []string{"General", "web app"} {
		if _, err := s.Create(t.Context(), s.acme, s.bo, taken); !errors.Is(err, channels.ErrNameTaken) {
			t.Errorf("create %q: err=%v, want ErrNameTaken", taken, err)
		}
		if _, err := s.Rename(t.Context(), s.acme, app, s.ana, taken); !errors.Is(err, channels.ErrNameTaken) {
			t.Errorf("rename to %q: err=%v, want ErrNameTaken", taken, err)
		}
	}
	if got, err := s.Rename(t.Context(), s.acme, app, s.bo, "App"); err != nil || got.Name != "app" || got.Joined {
		t.Errorf("its own name again: %+v %v", got, err)
	}
	if _, err := s.Create(t.Context(), s.other, s.cy, "app"); err != nil {
		t.Errorf("another workspace may use the same name: %v", err)
	}
}

func TestPublicChannelNamesUseNFC(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	created, err := s.Create(ctx, s.acme, s.ana, "cafe\u0301")
	if err != nil || created.Name != "café" {
		t.Fatalf("create: %q, %v", created.Name, err)
	}
	if _, err := s.Create(ctx, s.acme, s.bo, "café"); !errors.Is(err, channels.ErrNameTaken) {
		t.Errorf("duplicate: %v", err)
	}
	// An older channel may still have a separate accent.
	if _, err := s.pool.Exec(ctx, "UPDATE channels SET name = $1 WHERE id = $2", "cafe\u0301", created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, s.acme, s.bo, "café"); !errors.Is(err, channels.ErrNameTaken) {
		t.Errorf("create beside an old name: %v", err)
	}
	app := s.create(t, "app")
	if _, err := s.Rename(ctx, s.acme, app, s.ana, "café"); !errors.Is(err, channels.ErrNameTaken) {
		t.Errorf("rename beside an old name: %v", err)
	}
}

func TestSameNameAtTheSameMoment(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	results := make(chan error, 10)
	for range 10 {
		go func() {
			_, err := s.Create(t.Context(), s.acme, s.ana, "app")
			results <- err
		}()
	}
	created := 0
	for range 10 {
		if err := <-results; err == nil {
			created++
		} else if !errors.Is(err, channels.ErrNameTaken) {
			t.Error(err)
		}
	}
	if created != 1 {
		t.Errorf("%d channels were created, want 1", created)
	}
}

func TestJoinAndLeave(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	for _, step := range []struct {
		do     func() (channels.Channel, error)
		joined bool
	}{
		{func() (channels.Channel, error) { return s.Join(t.Context(), s.acme, app, s.bo) }, true},
		{func() (channels.Channel, error) { return s.Join(t.Context(), s.acme, app, s.bo) }, true}, // again
		{func() (channels.Channel, error) { return s.Leave(t.Context(), s.acme, app, s.bo) }, false},
		{func() (channels.Channel, error) { return s.Leave(t.Context(), s.acme, app, s.bo) }, false},
	} {
		if got, err := step.do(); err != nil || got.Joined != step.joined {
			t.Fatalf("%+v %v, want joined=%v", got, err, step.joined)
		}
		if list := s.list(t, s.bo); list[0].Name != "app" || list[0].Joined != step.joined {
			t.Fatalf("Bo's list: %+v", list)
		}
		if list := s.list(t, s.ana); !list[0].Joined {
			t.Fatalf("Ana was moved too: %+v", list)
		}
	}
}

func TestArchivedChannelsAreReadOnly(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	for range 2 {
		if got, err := s.Archive(t.Context(), s.acme, app, s.ana); err != nil || !got.Archived || !got.Joined {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if _, err := s.Rename(t.Context(), s.acme, app, s.ana, "web"); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("rename: err=%v", err)
	}
	if _, err := s.Join(t.Context(), s.acme, app, s.bo); !errors.Is(err, channels.ErrArchived) {
		t.Errorf("join: err=%v", err)
	}
	if _, err := s.Create(t.Context(), s.acme, s.ana, "app"); !errors.Is(err, channels.ErrNameTaken) {
		t.Errorf("an archived channel keeps its name: err=%v", err)
	}
	for range 2 {
		if got, err := s.Restore(t.Context(), s.acme, app, s.bo); err != nil || got.Archived || got.Name != "app" {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if !s.list(t, s.ana)[0].Joined {
		t.Error("restoring forgot who was in it")
	}
}

// Someone archives the channel while Bo is joining. Bo must wait, and then be refused.
func TestJoiningWaitsForArchiving(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	archiving, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer archiving.Rollback(t.Context())
	if _, err := archiving.Exec(t.Context(), "UPDATE channels SET archived_at = now() WHERE id = $1", app); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := s.Join(t.Context(), s.acme, app, s.bo)
		result <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-result:
			t.Fatalf("it didn't wait: %v", err)
		default:
		}
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatalf("waiting for the database lock: %v", err)
		}
	}
	if err := archiving.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, channels.ErrArchived) {
		t.Fatalf("err=%v, want ErrArchived", err)
	}
}

// Only real changes are recorded, so pages don't reload their list for nothing.
func TestChangesAreRecorded(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	app := s.create(t, "app")
	do := func(_ channels.Channel, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // the second time, nothing changes
		do(s.Join(t.Context(), s.acme, app, s.bo))
	}
	do(s.Rename(t.Context(), s.acme, app, s.bo, "app"))
	do(s.Rename(t.Context(), s.acme, app, s.bo, "web"))
	for range 2 {
		do(s.Archive(t.Context(), s.acme, app, s.bo))
	}
	do(s.Restore(t.Context(), s.acme, app, s.bo))
	do(s.Leave(t.Context(), s.acme, app, s.bo))
	if _, err := s.Create(t.Context(), s.acme, s.ana, "web"); err == nil {
		t.Fatal("the name should be taken")
	}
	list, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(list) != 6 { // create, join, rename, archive, restore, leave
		t.Fatalf("%+v %v", list, err)
	}
	for _, event := range list {
		if event.Kind != events.ChannelsChanged || event.ChannelID != app {
			t.Errorf("%+v", event)
		}
	}
}

func TestChannelsOfOtherWorkspacesDontExist(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	for _, id := range []string{app, "00000000-0000-0000-0000-000000000000", "not an ID", ""} {
		for name, try := range map[string]func() (channels.Channel, error){
			"join":    func() (channels.Channel, error) { return s.Join(t.Context(), s.other, id, s.cy) },
			"leave":   func() (channels.Channel, error) { return s.Leave(t.Context(), s.other, id, s.cy) },
			"rename":  func() (channels.Channel, error) { return s.Rename(t.Context(), s.other, id, s.cy, "x") },
			"archive": func() (channels.Channel, error) { return s.Archive(t.Context(), s.other, id, s.cy) },
			"restore": func() (channels.Channel, error) { return s.Restore(t.Context(), s.other, id, s.cy) },
		} {
			if got, err := try(); !errors.Is(err, channels.ErrNotFound) || got != (channels.Channel{}) {
				t.Errorf("%s %q: %+v %v, want ErrNotFound", name, id, got, err)
			}
		}
	}
	if list := s.list(t, s.cy, s.other); len(list) != 1 {
		t.Errorf("Cy sees %+v", list)
	}
	// Even if our code had a mistake, the database refuses to mix workspaces.
	for name, who := range map[string][2]string{"channel": {s.other, s.cy}, "person": {s.acme, s.cy}} {
		if _, err := s.pool.Exec(t.Context(), "INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3)", who[0], app, who[1]); err == nil {
			t.Errorf("the database accepted a %s from another workspace", name)
		}
	}
}

// Ana owns Acme, and Bo is a member. Cy owns another workspace.
type setup struct {
	*channels.Service
	pool                     *pgxpool.Pool
	log                      *events.Log
	acme, other, ana, bo, cy string
}

func setUp(t *testing.T) setup {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := events.New(pool)
	s := setup{log: log, Service: channels.New(pool, log), pool: pool}
	for name, id := range map[string]*string{"ana": &s.ana, "bo": &s.bo, "cy": &s.cy} {
		if err := pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	places := workspaces.New(pool, log)
	acme, err1 := places.Create(t.Context(), s.ana, "Acme")
	other, err2 := places.Create(t.Context(), s.cy, "Other")
	_, code, err3 := places.Invite(t.Context(), acme, s.ana, "")
	_, err4 := places.Join(t.Context(), code, s.bo)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	s.acme, s.other = acme.ID, other.ID
	return s
}

func (s setup) create(t *testing.T, name string) (id string) {
	t.Helper()
	created, err := s.Create(t.Context(), s.acme, s.ana, name)
	if err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func (s setup) list(t *testing.T, person string, workspace ...string) []channels.Channel {
	t.Helper()
	list, err := s.List(t.Context(), append(workspace, s.acme)[0], person)
	if err != nil {
		t.Fatal(fmt.Errorf("list: %w", err))
	}
	return list
}

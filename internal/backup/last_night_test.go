package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/runs"
	"workbench/internal/secrets"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

func TestNightArchive(t *testing.T) {
	data, err := os.ReadFile("testdata/released/0.1.0-rc.1.tar")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Check(bytes.NewReader(data))
	if err != nil || report.Files == 0 || report.Missing != 0 {
		t.Fatalf("%+v, %v", report, err)
	}
	wrong := bytes.Replace(data, []byte(`"missing":0`), []byte(`"missing":1`), 1)
	for name, partial := range map[string][]byte{
		"upload":      data[:bytes.Index(data, []byte(filePrefix))+512+4],
		"database":    data[:bytes.Index(data, []byte(databaseName))+512+100],
		"last byte":   data[:len(data)-1],
		"last block":  data[:len(data)-512],
		"both blocks": data[:len(data)-1024],
		"wrong count": wrong,
	} {
		t.Run(name, func(t *testing.T) {
			for _, read := range []func(io.Reader) (Report, error){Check, CheckNewerToo} {
				if _, err := read(bytes.NewReader(partial)); !errors.Is(err, errDamaged) {
					t.Errorf("check: %v", err)
				}
			}
		})
	}
}

func TestNightInterrupted(t *testing.T) {
	old := newPlace(t)
	old.fill()
	fresh := emptyPlace(t)
	ctx := t.Context()
	for _, stage := range []struct {
		name, entry string
		offset      int
	}{
		{"start", firstName, 0},
		{"upload", filePrefix, 512 + 4},
		{"database", databaseName, 512 + 100},
		{"last byte", lastName, 4*512 - 1},
	} {
		t.Run(stage.name, func(t *testing.T) {
			var partial bytes.Buffer
			left := -1
			_, err := Write(ctx, old.address, old.folder, writerFunc(func(p []byte) (int, error) {
				if left < 0 && bytes.HasPrefix(p, []byte(stage.entry)) {
					left = stage.offset
				}
				if left >= 0 {
					if len(p) > left {
						n, _ := partial.Write(p[:left])
						return n, syscall.ENOSPC
					}
					left -= len(p)
				}
				return partial.Write(p)
			}))
			if !errors.Is(err, syscall.ENOSPC) || !strings.Contains(err.Error(), "no space left where") {
				t.Fatalf("write: %v", err)
			}
			want := errDamaged
			if stage.offset == 0 {
				want = errNotOne
			}
			if _, err := Check(bytes.NewReader(partial.Bytes())); !errors.Is(err, want) {
				t.Errorf("check: %v", err)
			}
			if _, err := Restore(ctx, fresh.address, fresh.folder, &partial); !errors.Is(err, want) {
				t.Errorf("restore: %v", err)
			}
			fresh.expectNothing(stage.name)
		})
	}
}

// Somebody deletes a photo while a long backup runs. That's no reason to lose the backup of the night.
func TestNightDeletedMeanwhile(t *testing.T) {
	old := newPlace(t)
	old.fill()
	ctx := t.Context()
	var message string
	old.check(old.db.QueryRow(ctx, "SELECT message_id::text FROM files ORDER BY id LIMIT 1").Scan(&message))
	var data bytes.Buffer
	deleted := false
	report, err := Write(ctx, old.address, old.folder, writerFunc(func(p []byte) (int, error) {
		if !deleted {
			deleted = true
			old.check(old.chat.Delete(ctx, old.workspace, old.channel, message, old.ana))
			old.check(old.uploads.Sweep(ctx))
		}
		return data.Write(p)
	}))
	want := Report{Files: 1, Deleted: 1}
	if err != nil || report != want {
		t.Fatalf("write: %+v, %v", report, err)
	}
	if report, err := Check(bytes.NewReader(data.Bytes())); err != nil || report != want {
		t.Errorf("check: %+v, %v", report, err)
	}
	fresh := emptyPlace(t)
	if report, err := Restore(ctx, fresh.address, fresh.folder, &data); err != nil || report != want {
		t.Errorf("restore: %+v, %v", report, err)
	}
}

func TestNightWhileWorking(t *testing.T) {
	old := newPlace(t)
	old.fill()
	ctx := t.Context()
	log := events.New(old.db)
	spaces := workspaces.New(old.db, log)
	space, err := spaces.Access(ctx, old.workspace, old.ana)
	old.check(err)
	_, invite, err := spaces.Invite(ctx, space, old.ana, "Welcome")
	old.check(err)
	bo, session, err := old.people.SignUp(ctx, "Bo", "bo@example.com", password)
	old.check(err)
	_, err = spaces.Join(ctx, invite, bo.ID)
	old.check(err)
	_, open, computer := old.makeRuns(space, log, secrets.NewBox(secrets.NewKey()), bo.ID, session)
	var message string
	old.check(old.db.QueryRow(ctx, "SELECT message_id::text FROM files ORDER BY id LIMIT 1").Scan(&message))
	next := old.id()
	before := old.content()
	var data bytes.Buffer
	worked := false
	report, err := Write(ctx, old.address, old.folder, writerFunc(func(p []byte) (int, error) {
		// Hold up the database output until all four actions finish.
		if !worked && bytes.HasPrefix(p, []byte(databaseName)) {
			worked = true
			work, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			file, err := old.uploads.Upload(work, old.workspace, old.ana, "new.txt", 3, strings.NewReader("new"))
			if err != nil {
				return 0, err
			}
			_, err = old.chat.Send(work, old.workspace, old.channel, old.ana, next, "Later", file.ID)
			if err != nil {
				return 0, err
			}
			if err := old.chat.Delete(work, old.workspace, old.channel, message, old.ana); err != nil {
				return 0, err
			}
			if err := old.uploads.Sweep(work); err != nil {
				return 0, err
			}
			done, err := runs.New(old.db, log, tickets.Rights{}).End(work, computer, open.ID, runs.Result{State: runs.Finished})
			if err != nil {
				return 0, err
			}
			if done.State != runs.Finished {
				return 0, errors.New("run did not finish")
			}
		}
		return data.Write(p)
	}))
	old.check(err)
	first, err := Look(bytes.NewReader(data.Bytes()), database.Latest())
	old.check(err)
	checked, err := Check(bytes.NewReader(data.Bytes()))
	old.check(err)
	if !worked || report != (Report{Files: 2}) || checked != report || first.Files != 2 {
		t.Fatalf("worked %t, header %+v, write %+v, check %+v", worked, first, report, checked)
	}
	fresh := emptyPlace(t)
	_, err = Restore(ctx, fresh.address, fresh.folder, &data)
	old.check(err)
	if fresh.content() != before || old.content() == before {
		t.Fatal("expected only the restored copy to match the snapshot")
	}
}

package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/backup"
	"workbench/internal/database"
	"workbench/internal/files"
)

// Nobody but this file uses these two databases. A start that finds one deletes it.
const (
	nextName = user + "_new" // loaded from a backup, and not in use yet
	pastName = user + "_old" // replaced
)

const (
	beforeUpdate = "before-update-"
	beforeBack   = "before-going-back-"
	kept         = 3 // backups of each kind. A new one that was needed lets the oldest go
	// A backup has this before its name until the database has changed. So a try that failed never pushes out a
	// good one: there is at most one of each kind, and the next try replaces it.
	unused    = "unused-"
	dropLimit = 30 * time.Second
)

// Tests make a newer program of this one, and a full disk.
var (
	latest           = database.Latest
	migrate          = database.Migrate
	spareSpace int64 = 100 << 20 // that must stay free beside an update
)

// Update brings the database to the version of this program. If it holds something and has to change, a backup
// comes first. The changes happen in a second database that is loaded from this backup, which also shows that the
// backup is good. Only when all of it has worked does the second one take the place of the first, in one step. So
// whatever goes wrong before that, also a power cut, the program from before still finds everything as it was.
func (d *Database) Update(ctx context.Context, out io.Writer) error {
	if err := d.clear(ctx); err != nil {
		return err
	}
	version, err := d.version(ctx)
	if err != nil {
		return err
	}
	d.place.settle(version)
	if version >= latest() { // up to date, or too new, which migrate refuses
		return migrate(ctx, d.Address)
	}
	if used, err := d.used(ctx); err != nil {
		return err
	} else if !used { // new, or a first start was cut off while it made the tables. Those can't be backed up
		return migrate(ctx, d.Address)
	}
	fmt.Fprintln(out, "This is a new version. First it saves a backup, then it updates your data. With many messages, this takes a while. Don't turn off the computer.")
	path, err := d.save(ctx, beforeUpdate, out)
	if err != nil {
		return fmt.Errorf("the update didn't begin, because there is no good backup. Nothing was changed, and the version from before still works: %w", err)
	}
	if err := d.replace(ctx, path, migrate); err != nil {
		return fmt.Errorf("the update didn't work. Nothing was changed, and the version from before still works: %w", err)
	}
	fmt.Fprintln(out, "Your data is updated. The backup is", d.place.use(path))
	return nil
}

// GoBack brings back what the last update found. It's for the program from before that update. What people wrote
// since then goes into a backup of its own first.
func (d *Database) GoBack(ctx context.Context, out io.Writer) error {
	if err := d.clear(ctx); err != nil {
		return err
	}
	version, err := d.version(ctx)
	if err != nil {
		return err
	}
	if version <= latest() {
		return errors.New("your data fits this version of Workngn, so nothing was changed. To go back to an older version, install that one first, and run this command with it")
	}
	d.place.settle(version)
	path, made := d.place.newest()
	if path == "" {
		return fmt.Errorf("there is no backup in %s that this version can open. Nothing was changed", d.place.path("backups"))
	}
	fmt.Fprintln(out, "Going back. With many messages, this takes a while. Don't turn off the computer.")
	present, err := d.save(ctx, beforeBack, out)
	if err != nil {
		return fmt.Errorf("nothing was changed, because what is there now can't be saved first: %w", err)
	}
	if err := d.replace(ctx, path, func(context.Context, string) error { return nil }); err != nil {
		return fmt.Errorf("that didn't work, and nothing was changed: %w", err)
	}
	present = d.place.use(present)
	fmt.Fprintf(out, "Everything is as it was on %s. You can start Workngn now.\n", made.Local().Format("2 January 2006 at 15:04"))
	fmt.Fprintf(out, "What came after that is in %s. Only the newer version can open it.\n", present)
	return nil
}

// save makes a whole backup or none, and reads it once more from the disk.
func (d *Database) save(ctx context.Context, kind string, out io.Writer) (path string, err error) {
	p := d.place
	if err := d.enoughSpace(ctx); err != nil {
		return "", err
	}
	folder, err := files.OpenFolder(p.Files())
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(p.path("backups"), 0o700); err != nil {
		return "", p.reason("make a folder", err)
	}
	half, err := os.CreateTemp(p.path("backups"), "half-") // only this person can read it
	if err != nil {
		return "", p.reason("save the backup", err)
	}
	defer os.Remove(half.Name())
	defer half.Close()
	report, err := backup.Write(ctx, d.Address, folder, half)
	if err == nil {
		err = half.Sync()
	}
	if err == nil {
		_, err = half.Seek(0, io.SeekStart)
	}
	if err == nil {
		_, err = backup.CheckNewerToo(half)
	}
	if err != nil {
		return "", p.reason("save the backup", err)
	}
	if report.Missing > 0 {
		fmt.Fprintf(out, "Warning: uploaded files that were already missing before: %d.\n", report.Missing)
	}
	for path == "" || isThere(path) { // never over another one
		path = p.path("backups", unused+kind+time.Now().UTC().Format("20060102-150405.000000")+".tar")
	}
	if err := os.Rename(half.Name(), path); err != nil {
		return "", p.reason("save the backup", err)
	}
	for _, failed := range p.backups(unused + kind) {
		if failed != path {
			os.Remove(failed)
		}
	}
	return path, syncFolder(p.path("backups"))
}

// enoughSpace asks before anything begins, because Postgres stops when the disk is full. An update needs the
// backup, the second database, and what Postgres notes about loading it: each at most as large as the first one.
func (d *Database) enoughSpace(ctx context.Context) error {
	var need int64
	err := d.on(ctx, user, func(conn *pgx.Conn) error {
		return conn.QueryRow(ctx, "SELECT 3 * pg_database_size(current_database())").Scan(&need)
	})
	if err != nil {
		return err
	}
	err = filepath.WalkDir(d.place.Files(), func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err == nil {
			need += info.Size()
		}
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("look at the uploaded files: %w", err)
	}
	need += spareSpace
	if free := d.place.space(); free < uint64(need) {
		return &Fault{"diskFull", fmt.Sprintf("this needs %d MB of free space on the disk, and %d MB are missing. Make space, then start again", need>>20, (uint64(need)-free)>>20+1)}
	}
	return nil
}

// replace loads a backup into a second database, lets change work on it, and puts it in the place of the first.
func (d *Database) replace(ctx context.Context, path string, change func(ctx context.Context, address string) error) (err error) {
	from, err := os.Open(path)
	if err != nil {
		return err
	}
	defer from.Close()
	// Uploaded files are added from what the backup has, so it has to be whole before the first one.
	if _, err := backup.Check(from); err != nil {
		return err
	}
	if _, err := from.Seek(0, io.SeekStart); err != nil {
		return err
	}
	folder, err := files.OpenFolder(d.place.Files())
	if err != nil {
		return err
	}
	next := address(d.place.path("run"), nextName)
	defer func() {
		if err != nil {
			err = d.place.reason("load the backup and update it", err)
			after, cancel := context.WithTimeout(context.WithoutCancel(ctx), dropLimit) // also after Ctrl+C
			defer cancel()
			d.clear(after) // otherwise the next start does it
		}
	}()
	if err := d.exec(ctx, "CREATE DATABASE "+nextName); err != nil {
		return err
	}
	if _, err := backup.RestoreBeside(ctx, next, folder, from); err != nil {
		return err
	}
	if err := change(ctx, next); err != nil {
		return err
	}
	// Whoever stops the program now waits for this step, so that it's clear whether it happened.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dropLimit)
	defer cancel()
	err = d.on(ctx, "postgres", func(conn *pgx.Conn) error {
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "ALTER DATABASE "+user+" RENAME TO "+pastName)
			if err == nil {
				_, err = tx.Exec(ctx, "ALTER DATABASE "+nextName+" RENAME TO "+user)
			}
			return err
		})
	})
	if err != nil {
		return err
	}
	d.clear(ctx) // otherwise the next start does it. The backup has all of it
	return nil
}

// clear deletes what an update left that was cut off, before or after the step that counts.
func (d *Database) clear(ctx context.Context) error {
	halves, _ := filepath.Glob(filepath.Join(quoteGlob(d.place.path("backups")), "half-*"))
	for _, half := range halves {
		os.Remove(half)
	}
	return d.on(ctx, "postgres", func(conn *pgx.Conn) error {
		for _, name := range []string{nextName, pastName} {
			if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
				return d.place.reason("clean up after an update", err)
			}
		}
		return nil
	})
}

// version returns the number of the last change in the database, or 0 for a new one.
func (d *Database) version(ctx context.Context) (version int64, err error) {
	err = d.on(ctx, user, func(conn *pgx.Conn) error {
		var used bool
		if err := conn.QueryRow(ctx, "SELECT to_regclass('goose_db_version') IS NOT NULL").Scan(&used); err != nil || !used {
			return err
		}
		version, err = database.Version(ctx, conn)
		return err
	})
	return version, err
}

// used says whether anybody has an account. Everything else in the database belongs to one.
func (d *Database) used(ctx context.Context) (used bool, err error) {
	err = d.on(ctx, user, func(conn *pgx.Conn) error {
		var made bool
		if err := conn.QueryRow(ctx, "SELECT to_regclass('users') IS NOT NULL").Scan(&made); err != nil || !made {
			return err
		}
		return conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM users)").Scan(&used)
	})
	return used, err
}

func (d *Database) on(ctx context.Context, name string, do func(*pgx.Conn) error) error {
	conn, err := pgx.Connect(ctx, address(d.place.path("run"), name))
	if err != nil {
		return fmt.Errorf("can't open the database: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	return do(conn)
}

func (d *Database) exec(ctx context.Context, sql string) error {
	return d.on(ctx, "postgres", func(conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, sql)
		return err
	})
}

// backups returns those of one kind, the newest first.
func (p *Place) backups(kind string) []string {
	paths, _ := filepath.Glob(filepath.Join(quoteGlob(p.path("backups")), kind+"*.tar"))
	slices.Sort(paths) // the time is in the name
	slices.Reverse(paths)
	return paths
}

// newest finds the backup from before an update that this program can open.
func (p *Place) newest() (path string, made time.Time) {
	for _, path := range p.backups(beforeUpdate) {
		from, err := os.Open(path)
		if err != nil {
			continue
		}
		made, _, err = backup.Made(from)
		from.Close()
		if err == nil {
			return path, made
		}
	}
	return "", time.Time{}
}

// use gives a backup its lasting name, after the database has changed, and lets the oldest go. If that doesn't work,
// the next start does it.
func (p *Place) use(path string) string {
	name := strings.TrimPrefix(filepath.Base(path), unused)
	lasting := p.path("backups", name)
	if isThere(lasting) || os.Rename(path, lasting) != nil {
		return path
	}
	syncFolder(p.path("backups"))
	for _, kind := range []string{beforeUpdate, beforeBack} {
		if strings.HasPrefix(name, kind) {
			p.deleteOld(kind, lasting)
		}
	}
	return lasting
}

// settle finds a backup whose update was cut off right after the database had changed: it has another version.
func (p *Place) settle(version int64) {
	for _, path := range p.backups(unused) {
		from, err := os.Open(path)
		if err != nil {
			continue
		}
		_, before, err := backup.Made(from)
		from.Close()
		if (err == nil || errors.Is(err, database.ErrNewer)) && before != version {
			p.use(path)
		}
	}
}

// deleteOld never deletes the one that was just made, whatever the clock says.
func (p *Place) deleteOld(kind, latest string) {
	paths := slices.DeleteFunc(p.backups(kind), func(path string) bool { return path == latest })
	for _, path := range paths[min(kept-1, len(paths)):] {
		os.Remove(path)
	}
}

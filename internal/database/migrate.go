package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// The numbered changes are built into the program, so there are no extra files to install.
//
//go:embed migrations/*.sql
var migrations embed.FS

// ErrNewer means that this program doesn't know everything that is in the database.
var ErrNewer = errors.New("a newer version of this program has used this database. Use that version again, or a newer one")

// Latest is the number of the last change that this program knows.
var Latest = sync.OnceValue(func() (latest int64) {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		panic(err) // can't happen, because the folder is built in
	}
	for _, entry := range entries {
		if number, err := goose.NumericComponent(entry.Name()); err == nil {
			latest = max(latest, number)
		}
	}
	return latest
})

// Version returns the number of the last change that a database has.
func Version(ctx context.Context, db interface {
	QueryRow(ctx context.Context, sql string, values ...any) pgx.Row
}) (version int64, err error) {
	// Migrate never undoes a change, so the highest number is the last one.
	err = db.QueryRow(ctx, "SELECT max(version_id) FROM goose_db_version").Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("the database isn't prepared, so there is nothing in it yet: %w", err)
	}
	return version, nil
}

// CheckVersion returns an error unless the database has exactly the changes that this program knows.
func CheckVersion(ctx context.Context, pool *pgxpool.Pool) error {
	version, err := Version(ctx, pool)
	switch {
	case err != nil:
		return fmt.Errorf("%w. Run \"server migrate\" first", err)
	case version > Latest():
		return ErrNewer
	case version < Latest():
		return errors.New("the database is from an older version of this program. Make a backup, then run \"server migrate\" first")
	}
	return nil
}

// Migrate applies every numbered change this database doesn't have yet, in order. It returns ErrNewer
// for a database that a newer program has changed.
func Migrate(ctx context.Context, address string) error {
	db, provider, err := newProvider(address)
	if err != nil {
		return err
	}
	defer db.Close()

	pingCtx, cancel := context.WithTimeout(ctx, connectLimit)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read the database's version: %w", err)
	}
	if version > Latest() {
		return ErrNewer
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("update database structure: %w", err)
	}
	return nil
}

// newProvider prepares goose, the library that applies the changes and records which are done.
func newProvider(address string) (*sql.DB, *goose.Provider, error) {
	config, err := pgx.ParseConfig(address)
	if err != nil {
		return nil, nil, errAddress
	}
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, nil, err
	}
	// If two servers start together, one waits for the other: it tries every second, for 5 minutes.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return nil, nil, err
	}
	db := stdlib.OpenDB(*config)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("prepare database changes: %w", err)
	}
	return db, provider, nil
}

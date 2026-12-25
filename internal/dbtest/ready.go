package dbtest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Ready is like Empty, but the database has all tables. migrate is database.Migrate, which this package can't
// import, because the tests of database import this one. Running every migration for each test takes
// long, so that happens once, and each test gets a copy.
func Ready(t *testing.T, migrate func(ctx context.Context, address string) error) string {
	t.Helper()
	main := os.Getenv("TEST_DATABASE_URL")
	if main == "" {
		t.Fatal("TEST_DATABASE_URL is not set. Run: make test")
	}
	once.Do(func() { template, errTemplate = makeTemplate(main, migrate) })
	if errTemplate != nil {
		t.Fatal(errTemplate)
	}
	return create(t, template)
}

// Copy is a new database with all that the one at address holds. Nobody may be connected to that one.
func Copy(t *testing.T, address string) string {
	t.Helper()
	from, err := url.Parse(address)
	if err != nil {
		t.Fatal("the address can't be read")
	}
	return create(t, strings.TrimPrefix(from.Path, "/"))
}

var (
	once        sync.Once
	template    string
	errTemplate error
)

const templateLock = 7_301_944_120 // any number that only this uses. It lets one package make the template at a time

// makeTemplate returns the name of the database that tests copy. It stays there for the next packages and
// runs. Its name comes from the migrations, so a changed one makes a new template, and the old ones go.
func makeTemplate(main string, migrate func(ctx context.Context, address string) error) (string, error) {
	ctx := context.Background() // it's for all tests, so no single one may end it
	version, err := migrations()
	if err != nil {
		return "", err
	}
	name := "template_" + version
	conn, err := pgx.Connect(ctx, main)
	if err != nil {
		return "", err
	}
	defer conn.Close(ctx) // this also gives the lock back
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLock); err != nil {
		return "", err
	}
	rows, _ := conn.Query(ctx, `SELECT datname FROM pg_database WHERE datname ~ '^template_[0-9a-f]{16}(_new)?$'`) // CollectRows reports the error
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	for _, old := range found {
		if old == name {
			return name, nil
		}
	}
	for _, old := range found {
		if _, err := conn.Exec(ctx, "DROP DATABASE "+old+" WITH (FORCE)"); err != nil {
			return "", err
		}
	}
	// It gets its name only when it's complete, because someone can stop the tests in the middle.
	address, err := url.Parse(main)
	if err != nil {
		return "", errors.New("TEST_DATABASE_URL can't be read")
	}
	address.Path = "/" + name + "_new"
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name+"_new"); err != nil {
		return "", err
	}
	if err := migrate(ctx, address.String()); err != nil {
		return "", err
	}
	_, err = conn.Exec(ctx, "ALTER DATABASE "+name+"_new RENAME TO "+name)
	return name, err
}

// migrations returns a short sum of all migrations.
func migrations() (string, error) {
	_, here, _, _ := runtime.Caller(0)
	files, err := filepath.Glob(filepath.Join(filepath.Dir(here), "../database/migrations/*.sql"))
	if err != nil || len(files) == 0 {
		return "", fmt.Errorf("found no migrations beside %s", here)
	}
	sum := sha256.New()
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(sum, "%s %d\n%s", filepath.Base(file), len(text), text)
	}
	return hex.EncodeToString(sum.Sum(nil))[:16], nil
}

// Package dbtest gives each test its own empty Postgres database.
package dbtest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Empty creates a database for one test, returns its address, and deletes it afterwards.
func Empty(t *testing.T) string {
	t.Helper()
	return create(t, "")
}

// create makes the database as a copy of template, or empty without one.
func create(t *testing.T, template string) string {
	t.Helper()
	main := os.Getenv("TEST_DATABASE_URL")
	if main == "" {
		t.Fatal("TEST_DATABASE_URL is not set. Run: make test")
	}
	name := "test_" + strings.ToLower(rand.Text())
	if template != "" {
		// The usual way to copy writes every page to Postgres's log, which takes long when many tests start at once.
		template = " TEMPLATE " + template + " STRATEGY file_copy"
	}
	execute(t, main, "CREATE DATABASE "+name+template)
	t.Cleanup(func() { execute(t, main, "DROP DATABASE "+name+" WITH (FORCE)") })

	address, err := url.Parse(main)
	if err != nil {
		t.Fatal(err)
	}
	address.Path = "/" + name
	// Nobody needs a test's data after a crash. So its changes don't wait until the disk has them.
	settings := address.Query()
	settings.Set("options", "-csynchronous_commit=off")
	address.RawQuery = settings.Encode()
	return address.String()
}

// Pooled adds to the address how many connections a pool opens at most. Without it, that depends on
// the computer, and a test could wait forever on a small one. GitHub's Postgres accepts 100 in all:
// enough for 4 packages, 4 tests at once in each, and 6 connections for each test.
func Pooled(address string) string {
	pooled, err := url.Parse(address)
	if err != nil {
		panic(err) // Empty has already read it once
	}
	settings := pooled.Query()
	settings.Set("pool_max_conns", "5")
	pooled.RawQuery = strings.ReplaceAll(settings.Encode(), "+", "%20") // Postgres takes a + for a plus sign
	return pooled.String()
}

// Connect opens one connection. The test must close it.
// It doesn't use t.Context, because that has already ended during clean-up.
func Connect(t *testing.T, address string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), address)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

// ExtensionExists reports whether a Postgres extension is installed in the database.
func ExtensionExists(t *testing.T, address, name string) bool {
	t.Helper()
	conn := Connect(t, address)
	defer conn.Close(context.Background())
	var exists bool
	err := conn.QueryRow(context.Background(),
		"SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)", name).Scan(&exists)
	if err != nil {
		t.Fatal(err)
	}
	return exists
}

func execute(t *testing.T, address, sql string) {
	t.Helper()
	conn := Connect(t, address)
	defer conn.Close(context.Background())
	if _, err := conn.Exec(context.Background(), sql); err != nil {
		t.Fatal(err)
	}
}

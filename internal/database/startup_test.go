package database

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"workbench/internal/dbtest"
)

func TestConnectionAdvice(t *testing.T) {
	address, err := url.Parse(dbtest.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	address.Path = "/isnt_there"
	pool, missing := Open(t.Context(), address.String())
	if missing == nil {
		pool.Close()
		t.Fatal("expected an error")
	}
	for want, err := range map[string]error{
		"doesn't exist. Create it": missing,
		// The test database asks for no password.
		"refused the password. Check": cantConnect(fmt.Errorf("connect: %w", &pgconn.PgError{Code: "28P01"})),
		"running: connection refused": cantConnect(errors.New("connection refused")),
	} {
		if text := err.Error(); !strings.Contains(text, want) || !strings.Contains(text, "DATABASE_URL") {
			t.Errorf("got %q, want %q and DATABASE_URL", text, want)
		}
	}
}

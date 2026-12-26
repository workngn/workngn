package httpapi

import (
	"context"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
)

const databaseNotice = "The server can't reach its database. Try again in a moment."

func TestDatabaseRestartReply(t *testing.T) {
	log := captureLog(t)
	for _, code := range []string{"57P01", "57P02", "57P03", "08006"} {
		rec := httptest.NewRecorder()
		writeProblem(rec, &pgconn.PgError{Code: code, Message: "private"})
		if rec.Code != 503 || strings.TrimSpace(rec.Body.String()) != `{"code":"server_error","message":"`+databaseNotice+`"}` {
			t.Errorf("%s: %d %s", code, rec.Code, rec.Body)
		}
	}
	if log.Len() != 0 {
		t.Error("logged each request")
	}
}

// A restart can close the socket while the new connection is still opening.
func TestDatabaseDropsNewConnections(t *testing.T) {
	config, err := pgxpool.ParseConfig("postgres://localhost/test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		client, peer := net.Pipe()
		go func() { defer peer.Close(); pgproto3.NewBackend(peer, peer).ReceiveStartupMessage() }()
		return client, nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	people := accounts.New(pool, false)
	defer people.StopMail()
	log := captureLog(t)
	handler := server{db: pool, accounts: people}.handler()
	for _, path := range []string{"/api/v1/me", "/api/v1/health", "/api/v1/me"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 503 || path == "/api/v1/me" && !strings.Contains(rec.Body.String(), databaseNotice) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if log.Len() != 0 {
		t.Error("logged each request")
	}
}

// Package database connects to Postgres and keeps its structure up to date.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// connectLimit is how long we wait for the database to answer at first.
const connectLimit = 5 * time.Second

// errAddress leaves out the details on purpose: they could contain the password.
var errAddress = errors.New("DATABASE_URL is invalid. Use a Postgres address like postgres://localhost/workngn")

// cantConnect keeps the reason, such as a wrong password or a missing database. The library names the
// user, the database and the host in it, but never the password.
func cantConnect(err error) error {
	return fmt.Errorf("can't connect to Postgres. Check DATABASE_URL, and that Postgres is running: %w", err)
}

// Open connects to the database and checks that it answers.
// The result is a pool: a set of connections that many requests share.
func Open(ctx context.Context, address string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		return nil, errAddress
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, cantConnect(err)
	}
	ctx, cancel := context.WithTimeout(ctx, connectLimit)
	defer cancel()
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, cantConnect(err)
	}
	return pool, nil
}

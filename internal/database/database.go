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
var errAddress = errors.New("the database address is not valid")

// Open connects to the database and checks that it answers.
// The result is a pool: a set of connections that many requests share.
func Open(ctx context.Context, address string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		return nil, errAddress
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, connectLimit)
	defer cancel()
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}

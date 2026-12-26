// Package database connects to Postgres and keeps its structure up to date.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// connectLimit is how long we wait for the database to answer at first.
const connectLimit = 5 * time.Second

// errAddress leaves out the details on purpose: they could contain the password.
var errAddress = errors.New("DATABASE_URL is invalid. Use a Postgres address like postgres://localhost/workngn")

// cantConnect says what to do about the two most likely mistakes. For all others it keeps the reason. The
// library names the user, the database and the host in it, but never the password.
func cantConnect(err error) error {
	if problem, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch problem.Code {
		case "28P01":
			return errors.New("Postgres refused the password. Check the user and the password in DATABASE_URL")
		case "3D000":
			return errors.New("the database in DATABASE_URL doesn't exist. Create it, or correct its name")
		}
	}
	return fmt.Errorf("can't connect to Postgres. Check DATABASE_URL, and that Postgres is running: %w", err)
}

// Open connects to the database and checks that it answers.
// The result is a pool: a set of connections that many requests share.
func Open(ctx context.Context, address string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(address)
	if err != nil {
		return nil, errAddress
	}
	return openPool(ctx, config)
}

func openPool(ctx context.Context, config *pgxpool.Config) (*pgxpool.Pool, error) {
	if config.ConnConfig.ConnectTimeout == 0 {
		config.ConnConfig.ConnectTimeout = connectLimit
	}
	follow(config)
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

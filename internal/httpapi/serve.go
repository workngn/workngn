package httpapi

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"workbench/internal/events"
)

// ServeUntilStopped drains requests, live connections and pending work under one deadline.
func ServeUntilStopped(ctx context.Context, listener net.Listener, server *http.Server, live *events.Log, stopLimit time.Duration, finish ...func(context.Context) error) error {
	server.RegisterOnShutdown(live.Stop)
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// ctx has ended, so this limit needs a fresh one.
	limit, cancel := context.WithTimeout(context.Background(), stopLimit)
	defer cancel()
	if err := server.Shutdown(limit); err != nil {
		server.Close()
		return fmt.Errorf("stopped before every request was finished: %w", err)
	}
	// Shutdown doesn't wait for live connections, and they still need the database.
	if err := live.Wait(limit); err != nil {
		return fmt.Errorf("stopped before every live connection was finished: %w", err)
	}
	for _, wait := range finish {
		if err := wait(limit); err != nil {
			return fmt.Errorf("stopped before everything was finished: %w", err)
		}
	}
	return nil
}

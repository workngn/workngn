package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"workbench/internal/buildinfo"
	"workbench/internal/config"
	"workbench/internal/local"
	"workbench/internal/runner/keyplaces"
)

// onThisComputer runs Workngn for the person at this computer, with a Postgres of its own, until ctx ends.
func onThisComputer(ctx context.Context, programs string, out io.Writer) error {
	if runtime.GOOS != "darwin" {
		return errors.New("this works only on a Mac so far. On other computers, use compose.yaml: docs/own-server.md says how")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find the home folder: %w", err)
	}
	settings, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("find the settings folder: %w", err)
	}
	// It is a list of places that agents never open. So the folder and the port can't be others. Each app has its own.
	return startLocal(ctx, keyplaces.Local(home, buildinfo.Channel()), programs, noAgents(keyplaces.Runners(settings)), out)
}

// noAgents makes sure that no agent works while the folder is made. An agent that started before that wouldn't
// know that it has to stay away.
func noAgents(runners []string) func() (func(), error) {
	return func() (func(), error) {
		var locks []func()
		done := func() {
			for _, unlock := range locks {
				unlock()
			}
		}
		for _, runner := range runners {
			if _, err := os.Stat(runner); errors.Is(err, fs.ErrNotExist) {
				continue // its agents never worked here
			}
			unlock, err := local.Lock(filepath.Join(runner, "lock"))
			if err != nil {
				done()
				if errors.Is(err, local.ErrBusy) {
					err = errors.New("this computer is connected to a Workngn, and agents may work on it. For the first start, quit the Workngn app or the runner, also Workngn Beta and Workngn Canary. You can open them again right afterwards")
				}
				return nil, err
			}
			locks = append(locks, unlock)
		}
		return done, nil
	}
}

func startLocal(ctx context.Context, at keyplaces.Place, programs string, may func() (func(), error), out io.Writer) (err error) {
	for _, setting := range os.Environ() { // these are for another Postgres of this person
		if name, _, _ := strings.Cut(setting, "="); strings.HasPrefix(name, "PG") {
			os.Unsetenv(name)
		}
	}
	// Closing the window of a terminal must stop everything too.
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGHUP)
	defer stop()
	asked := ctx
	defer func() {
		if asked.Err() != nil && errors.Is(err, context.Canceled) {
			err = nil // somebody stopped it while it was starting
		}
	}()

	place, err := local.Open(at.Folder, at.Port, may)
	if err != nil {
		return err
	}
	defer place.Close()
	key, err := place.KeyFile()
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Starting. The first time takes a few seconds longer.")
	database, err := place.StartDatabase(ctx, programs)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, database.Stop()) }()

	// Without its database, the page would only show errors. So the server stops too.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-database.Ended:
			cancel()
		case <-ctx.Done():
		}
	}()
	values := map[string]string{
		"DATABASE_URL": database.Address, "PUBLIC_URL": place.Address(), "ONLY_PUBLIC_URL": "true",
		"SECRETS_KEY_FILE": key, "FILES_FOLDER": place.Files(),
	}
	settings, err := config.Load(func(name string) (string, bool) { value, ok := values[name]; return value, ok })
	if err == nil {
		err = migrate(ctx, settings, io.Discard)
	}
	if err == nil {
		err = serveOn(ctx, place.Listener, settings, out)
	}
	select {
	case <-database.Ended:
		return database.Why()
	default:
		return err
	}
}

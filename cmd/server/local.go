package main

import (
	"cmp"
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

	"workbench/internal/accounts"
	"workbench/internal/buildinfo"
	"workbench/internal/config"
	data "workbench/internal/database"
	"workbench/internal/local"
	"workbench/internal/runner/keyplaces"
)

// onThisComputer runs Workngn for the person at this computer, with a Postgres of its own, until ctx ends. The
// other commands only save the data, or exchange it: for that from before the last update, or for that of a backup. app
// is nil if they started it in a terminal.
func onThisComputer(ctx context.Context, args []string, app *localApp, out io.Writer) error {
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
	at := keyplaces.Local(home, buildinfo.Channel())
	return localCommand(ctx, at, args, noAgents(keyplaces.Runners(settings)), app, out)
}

func localCommand(ctx context.Context, at keyplaces.Place, args []string, may func() (func(), error), app *localApp, out io.Writer) error {
	programs := args[1]
	switch args[0] {
	case "local-back":
		return changeLocal(ctx, at, programs, out, func(ctx context.Context, database *local.Database) error { return database.GoBack(ctx, out) })
	case "local-save-backup":
		return saveLocal(ctx, at, programs, out)
	case "local-open-backup":
		return changeLocal(ctx, at, programs, out, func(ctx context.Context, database *local.Database) error {
			return database.OpenBackup(ctx, args[2], out)
		})
	}
	return startLocal(ctx, at, programs, may, app, out)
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
				if errors.Is(err, local.ErrLocked) {
					err = &local.Fault{Reason: "agentsWork", Text: "this computer is connected to a Workngn, and agents may work on it. For the first start, quit the Workngn app or the runner, also Workngn Beta and Workngn Canary. You can open them again right afterwards"}
				}
				return nil, err
			}
			locks = append(locks, unlock)
		}
		return done, nil
	}
}

func startLocal(ctx context.Context, at keyplaces.Place, programs string, may func() (func(), error), app *localApp, out io.Writer) error {
	return withDatabase(ctx, at, programs, may, app, out, func(ctx context.Context, place *local.Place, database *local.Database) error {
		key, err := place.KeyFile()
		if err != nil {
			return err
		}
		values := map[string]string{
			"DATABASE_URL": database.Address, "PUBLIC_URL": place.Address(), "ONLY_PUBLIC_URL": "true",
			"SECRETS_KEY_FILE": key, "FILES_FOLDER": place.Files(),
		}
		settings, err := config.Load(func(name string) (string, bool) { value, ok := values[name]; return value, ok })
		if err != nil {
			return err
		}
		app.openBackup(ctx, database)
		app.updates(ctx, database.Address)
		if err := database.Update(ctx, out); err != nil && ctx.Err() != nil {
			return ctx.Err() // somebody stopped it. Nothing was changed, and the next start begins again
		} else if errors.Is(err, data.ErrNewer) && app == nil {
			return fmt.Errorf("%w. To go back to how it was before the update, run: server local-back %q", err, programs)
		} else if err != nil {
			return err
		}
		ctx, end := context.WithCancel(ctx)
		defer app.finish() // a backup that is being saved, before its database stops
		defer end()        // comes first, also if serving failed
		return serveOn(ctx, place.Listener, settings, func(people *accounts.Service) (err error) {
			if app != nil {
				return app.serve(ctx, people, place, database)
			}
			err = announce(ctx, people, place.Listener, settings, out)
			if err == nil {
				place.Serves(true)
				context.AfterFunc(ctx, func() { place.Serves(false) })
			}
			return err
		})
	})
}

// saveLocal also works while Workngn runs, because it only reads.
func saveLocal(ctx context.Context, at keyplaces.Place, programs string, out io.Writer) error {
	save := func(ctx context.Context, database *local.Database) error {
		fmt.Fprintln(out, "Saving a backup. With many messages, this takes a while.")
		made, err := database.SaveBackup(ctx, out)
		if err != nil {
			return fmt.Errorf("no backup was saved: %w", err)
		}
		fmt.Fprintf(out, "Saved everything, with %d uploaded files, in %s (%s).\n", made.Files, made.Path, megabytes(made.Size))
		if made.Newer {
			fmt.Fprintln(out, "What is there comes from a newer version of Workngn. Only that version, or a later one, can open this backup.")
		}
		fmt.Fprintln(out, "It stays until you delete it. The file secrets-key isn't in it. Without that file, another computer can't read the saved keys of AI services and tools.")
		return nil
	}
	err := changeLocal(ctx, at, programs, out, save)
	if _, ok := errors.AsType[*local.Runs](err); !ok {
		return err
	}
	database, err := local.Running(at.Folder)
	if err != nil {
		return err
	}
	return save(ctx, database)
}

func megabytes(size int64) string { return fmt.Sprintf("%.1f MB", float64(size)/1e6) }

func changeLocal(ctx context.Context, at keyplaces.Place, programs string, out io.Writer, change func(context.Context, *local.Database) error) error {
	none := func() (func(), error) { return nil, errors.New("there is no Workngn on this computer yet") }
	return withDatabase(ctx, at, programs, none, nil, out, func(ctx context.Context, _ *local.Place, database *local.Database) error {
		return change(ctx, database)
	})
}

// withDatabase holds the folder of one app and runs its Postgres while do works. If Postgres ends, do has to stop.
func withDatabase(ctx context.Context, at keyplaces.Place, programs string, may func() (func(), error), app *localApp, out io.Writer, do func(context.Context, *local.Place, *local.Database) error) (err error) {
	programs, err = filepath.Abs(programs)
	if err != nil {
		return err
	}
	for _, setting := range os.Environ() { // these are for another Postgres of this person
		if name, _, _ := strings.Cut(setting, "="); strings.HasPrefix(name, "PG") {
			os.Unsetenv(name)
		}
	}
	// Backups need Postgres's programs of the same version, and not others that this person has.
	if err := os.Setenv("PATH", filepath.Join(programs, "bin")+string(filepath.ListSeparator)+os.Getenv("PATH")); err != nil {
		return err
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

	if err := local.CheckPrograms(programs); err != nil {
		return err
	}
	place, err := app.open(ctx, func() (*local.Place, error) { return local.Open(at.Folder, at.Port, may) })
	if err != nil {
		return err
	}
	defer place.Close()
	fmt.Fprintln(out, "Starting. The first time takes a few seconds longer.")
	database, err := place.StartDatabase(ctx, programs)
	if err != nil && asked.Err() != nil {
		return asked.Err() // somebody stopped it, which can end one of Postgres's programs by force
	} else if err != nil {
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
	err = do(ctx, place, database)
	select {
	case <-database.Ended:
		return database.Why()
	default:
	}
	if err != nil && asked.Err() == nil && reasonOf(err) != "diskFull" { // that one says more already
		return cmp.Or(place.Full(), err)
	}
	return err
}

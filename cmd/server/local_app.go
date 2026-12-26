package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/database"
	"workbench/internal/local"
)

// The desktop app starts "server local --app" and gets one JSON object on each line instead of sentences, as from
// the runner. Nobody else holds this pipe, so a link that signs the person in may go through it. It must never go
// anywhere else: every log goes to the error output.

const (
	longestLine = 8 << 10         // of the app. Longer ones don't count
	busyLimit   = 2 * time.Minute // to wait for a start from before that still saves
	busyPause   = 200 * time.Millisecond
)

type fields map[string]any

// localApp is the app at the other end. nil if a person started the command in a terminal.
type localApp struct {
	in      io.Reader
	chosen  string      // the backup that takes the place of what is there now, before the page opens
	signIns chan wayIn  // all ways into an account
	wishes  chan string // "backups" or "saveBackup"
	saving  atomic.Bool // or about to
	work    sync.WaitGroup
	stops   sync.Once

	mu    sync.Mutex
	out   io.Writer    // nil after the last line
	place *local.Place // whose page answers. nil before that
	gone  bool         // the page goes away, so no other start may be sent to it
}

// wayIn is "signIn", which the app also sends by itself. Or it is "openAccount" or "newPassword", only after a click in
// the app's own window, for the account that belongs to this computer. The name is empty if somebody has an account already.
type wayIn struct{ kind, name string }

// localForApp is onThisComputer for the app. Its last line says why it ended, or where another one runs.
func localForApp(ctx context.Context, programs, open string, in io.Reader, out io.Writer) error {
	// Without this, the system would end this program at once if the app is gone and we still write.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	a := newLocalApp(in, out)
	a.chosen = open
	return a.run(ctx, func(ctx context.Context) error { return onThisComputer(ctx, []string{"local", programs}, a, os.Stderr) })
}

func newLocalApp(in io.Reader, out io.Writer) *localApp {
	return &localApp{in: in, out: out, signIns: make(chan wayIn, 8), wishes: make(chan string, 8)}
}

func (a *localApp) run(ctx context.Context, work func(context.Context) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	a.tell("starting", nil)
	context.AfterFunc(ctx, a.stopping)
	go a.listen(stop)
	err := work(ctx)
	if runs, ok := errors.AsType[*local.Runs](err); ok {
		a.last("running", fields{"address": runs.Address})
		return nil
	}
	// The page may still be open. The other calls of stopping run beside this, and would often come too late.
	if ctx.Err() != nil || a.opened() {
		a.stopping()
	}
	reason, text := "stopped", "Workngn was stopped. Everything is saved."
	if err != nil {
		reason, text = reasonOf(err), sentence(err)
	}
	a.last("ended", fields{"reason": reason, "text": text})
	return err
}

// stopping says once that the page is going away. Before that, it makes sure that a new start waits, and isn't sent to
// this page. Whoever calls it later waits until that is done. After the last line, it says nothing.
func (a *localApp) stopping() {
	a.stops.Do(func() {
		a.mu.Lock()
		a.gone = true
		if a.place != nil {
			a.place.Serves(false)
		}
		a.mu.Unlock()
		a.tell("stopping", nil)
	})
}

// opens notes that the page of this place answers, if it isn't going away already.
func (a *localApp) opens(place *local.Place) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.place = place
	if !a.gone {
		place.Serves(true)
	}
}

func (a *localApp) opened() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.place != nil
}

func (a *localApp) tell(kind string, message fields) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.out == nil {
		return
	}
	line := fields{"kind": kind}
	for name, value := range message {
		line[name] = value
	}
	to := json.NewEncoder(a.out)
	to.SetEscapeHTML(false)
	to.Encode(line) // it ends the line. If the app is gone, listen notices
}

func (a *localApp) last(kind string, message fields) {
	a.tell(kind, message)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.out = nil
}

// listen reads what the app sends, and calls stop when the app says so or is gone, however that happened. It
// ignores what it doesn't know, because a newer app may send more.
func (a *localApp) listen(stop func()) {
	defer stop()
	lines := bufio.NewReaderSize(a.in, longestLine)
	tooLong := false
	for {
		line, err := lines.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			continue
		} else if err != nil {
			return // half a line at the end doesn't count
		}
		if tooLong {
			tooLong = false // this was its end
			continue
		}
		var message struct{ Kind, Name string }
		if json.Unmarshal(line, &message) != nil {
			continue
		}
		switch message.Kind {
		case "stop":
			return
		case "signIn", "openAccount", "newPassword":
			select {
			case a.signIns <- wayIn{message.Kind, message.Name}:
			default: // the app asks again and again without waiting
			}
		case "saveBackup", "backups":
			if message.Kind == "saveBackup" && a.saving.Swap(true) {
				continue // somebody clicked twice
			}
			select {
			case a.wishes <- message.Kind:
			default: // enough of them wait, and the answer to each is the same
				if message.Kind == "saveBackup" {
					a.saving.Store(false)
				}
			}
		}
	}
}

// updates tells the app if this version changes the data of an earlier one first. With the backup before it, that
// can take minutes.
func (a *localApp) updates(ctx context.Context, address string) {
	if a == nil {
		return
	}
	pool, err := database.Open(ctx, address)
	if err != nil {
		return // the update itself says why
	}
	defer pool.Close()
	if version, err := database.Version(ctx, pool); err == nil && version < database.Latest() {
		a.tell("updating", nil)
	}
}

// serve says that the page answers, and then answers the app until ctx ends. The setup code is told to nobody.
func (a *localApp) serve(ctx context.Context, people *accounts.Service, place *local.Place, database *local.Database) error {
	address := place.Address()
	account, err := people.StartHere(ctx, func() { a.tell("account", fields{"account": accounts.WithPassword}) })
	if err != nil {
		return err
	}
	a.opens(place) // first, because the app can start another one as soon as it hears this
	a.tell("ready", fields{"address": address, "account": account})
	// It also ends if the database crashes. Then the port is free at once, but a request that hangs holds up the last
	// line for some seconds. Until the app knows, its page would go on asking whoever takes the port.
	context.AfterFunc(ctx, a.stopping)
	a.work.Go(func() { a.lookAfterBackups(ctx, place, database) })
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case one := <-a.signIns:
				if one.kind == "signIn" {
					a.signIn(ctx, people, address, one.name)
				} else {
					a.forgotten(ctx, people, address, one.kind)
				}
			}
		}
	}()
	return nil
}

// finish waits until nothing of the app uses the database any more.
func (a *localApp) finish() {
	if a != nil {
		a.work.Wait()
	}
}

// openBackup puts the backup that the person chose in the place of what is there now. If that fails, nothing was
// changed, and Workngn starts with what it has.
func (a *localApp) openBackup(ctx context.Context, database *local.Database) {
	if a == nil || a.chosen == "" {
		return
	}
	a.tell("opening", nil)
	if err := database.OpenBackup(ctx, a.chosen, os.Stderr); err != nil && ctx.Err() == nil {
		slog.Error("the backup wasn't opened", "error", err)
		a.tell("backupNotOpened", fields{"reason": reasonOf(err), "text": sentence(err)})
	} else if err == nil {
		a.tell("backupOpened", nil)
	}
}

// lookAfterBackups does one thing after the other, until ctx ends. Then a backup that isn't whole goes away.
func (a *localApp) lookAfterBackups(ctx context.Context, place *local.Place, database *local.Database) {
	for {
		select {
		case <-ctx.Done():
			return
		case wish := <-a.wishes:
			if wish == "saveBackup" {
				made, err := database.SaveBackup(ctx, os.Stderr)
				a.saving.Store(false)
				if ctx.Err() != nil {
					return
				} else if err != nil {
					slog.Error("no backup was saved", "error", err)
					a.tell("backupNotSaved", fields{"reason": reasonOf(err), "text": sentence(err)})
				} else {
					a.tell("backupSaved", fields{"backup": forApp(made)})
				}
			}
			list := []fields{}
			for _, one := range place.Backups() {
				list = append(list, forApp(one))
			}
			a.tell("backups", fields{"kept": local.Kept, "backups": list})
		}
	}
}

func forApp(b local.Backup) fields {
	return fields{"name": b.Name, "path": b.Path, "why": b.Why, "made": b.Made.UnixMilli(), "size": b.Size, "files": b.Files, "missing": b.Missing, "opens": b.Opens, "newer": b.Newer}
}

func (a *localApp) signIn(ctx context.Context, people *accounts.Service, address, name string) {
	code, err := people.SignInHere(ctx, name)
	if ctx.Err() != nil {
		return
	}
	if invalid, ok := errors.AsType[accounts.InvalidError](err); ok {
		a.tell("nameAgain", fields{"text": invalid.Message})
	} else if errors.Is(err, accounts.ErrNeedsPassword) {
		a.tell("passwordNeeded", nil)
	} else if err != nil {
		slog.Error("the app couldn't sign in", "error", err)
		a.tell("signInFailed", fields{"text": "Workngn couldn't open your account. Try again."})
	} else {
		a.tell("signIn", fields{"link": accounts.OpenLink(address, code)})
	}
}

// forgotten helps somebody who doesn't know their password any more. Its links are as secret as the one of signIn.
func (a *localApp) forgotten(ctx context.Context, people *accounts.Service, address, kind string) {
	code, link, err := "", accounts.OpenLink, error(nil)
	if kind == "newPassword" {
		link = accounts.ResetLink
		code, err = people.ResetHere(ctx)
	} else {
		code, err = people.OpenHere(ctx)
	}
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, accounts.ErrNobodysHere) {
		a.tell("notForgotten", fields{"reason": "noAccount", "text": "No account with a password belongs to this computer. Everybody here signs in with an email address and a password of their own."})
	} else if err != nil {
		slog.Error("the app couldn't help after a forgotten password", "error", err)
		a.tell("notForgotten", fields{"text": "Workngn couldn't open your account. Try again."})
	} else {
		a.tell("forgotten", fields{"link": link(address, code)})
	}
}

// open waits for a start from before that still saves.
func (a *localApp) open(ctx context.Context, open func() (*local.Place, error)) (*local.Place, error) {
	for until := time.Now().Add(busyLimit); ; {
		place, err := open()
		if a == nil || !errors.Is(err, local.ErrBusy) || time.Now().After(until) {
			return place, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(busyPause):
		}
	}
}

// reasonOf is one word that the app knows. For all others, it shows the text.
func reasonOf(err error) string {
	if fault, ok := errors.AsType[*local.Fault](err); ok {
		return cmp.Or(fault.Reason, "error")
	}
	switch {
	case errors.Is(err, database.ErrNewer):
		return "tooNew"
	case errors.Is(err, fs.ErrPermission):
		return "noRights"
	}
	return "error"
}

func sentence(err error) string {
	text := strings.TrimSuffix(err.Error(), ".")
	return strings.ToUpper(text[:1]) + text[1:] + "."
}

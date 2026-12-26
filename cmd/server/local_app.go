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
	signIns chan string // names. Empty if somebody has an account already
	stops   sync.Once

	mu    sync.Mutex
	out   io.Writer    // nil after the last line
	place *local.Place // whose page answers. nil before that
	gone  bool         // the page goes away, so no other start may be sent to it
}

// localForApp is onThisComputer for the app. Its last line says why it ended, or where another one runs.
func localForApp(ctx context.Context, programs string, in io.Reader, out io.Writer) error {
	// Without this, the system would end this program at once if the app is gone and we still write.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	a := newLocalApp(in, out)
	return a.run(ctx, func(ctx context.Context) error { return onThisComputer(ctx, []string{"local", programs}, a, os.Stderr) })
}

func newLocalApp(in io.Reader, out io.Writer) *localApp {
	return &localApp{in: in, out: out, signIns: make(chan string, 8)}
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
		case "signIn":
			select {
			case a.signIns <- message.Name:
			default: // the app asks again and again without waiting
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
func (a *localApp) serve(ctx context.Context, people *accounts.Service, place *local.Place) error {
	address := place.Address()
	account, err := people.StartHere(ctx)
	if err != nil {
		return err
	}
	a.opens(place) // first, because the app can start another one as soon as it hears this
	a.tell("ready", fields{"address": address, "account": account})
	// It also ends if the database crashes. Then the port is free at once, but a request that hangs holds up the last
	// line for some seconds. Until the app knows, its page would go on asking whoever takes the port.
	context.AfterFunc(ctx, a.stopping)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case name := <-a.signIns:
				a.signIn(ctx, people, address, name)
			}
		}
	}()
	return nil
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

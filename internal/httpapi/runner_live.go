package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/computers"
	"workbench/internal/database"
)

// The runner stops after these codes, and connects again after every other one.
const (
	closeTakenOver    websocket.StatusCode = 4409
	closeDisconnected websocket.StatusCode = 4410
	closeWrongVersion websocket.StatusCode = 4426
)

// runnerProtocol grows when the messages change in a way that an older runner can't handle.
const runnerProtocol = 1

// notMember tells a runner why its computer was disconnected, when the connection ends and when it asks
// later. The runner knows this text, so change it in both places.
const notMember = "The owner of this computer isn't in the workspace any more."

var (
	errTakenOver    = errors.New("a newer connection took over")
	errWrongVersion = errors.New("the runner speaks another protocol")
	errRunnerGone   = errors.New("the runner doesn't answer")
)

// ConnectRunner keeps a computer online for as long as its WebSocket is open.
func (s server) ConnectRunner(w http.ResponseWriter, r *http.Request) {
	key, ok := runnerKey(w, r)
	if !ok {
		return
	}
	computer, err := s.computers.Find(r.Context(), key)
	if err != nil {
		writeProblem(w, err)
		return
	}
	// GoOnline checks the key again after this, so no disconnecting slips in between.
	signals, done := s.events.Subscribe(computer.WorkspaceID)
	defer done()

	conn, err := websocket.Accept(w, r, nil) // it refuses websites
	if err != nil {
		return // Accept has already answered
	}
	defer conn.CloseNow()
	// It ends only after the goodbye below. The library drops a connection whose reader is
	// cancelled, and then the runner would never learn the reason.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	err = s.serveRunner(ctx, conn, computer, signals)
	switch {
	case errors.Is(err, errTakenOver):
		conn.Close(closeTakenOver, "a newer connection took over")
	case errors.Is(err, computers.ErrNotMember):
		conn.Close(closeDisconnected, notMember)
	case errors.Is(err, computers.ErrDisconnected):
		conn.Close(closeDisconnected, "disconnected")
	case errors.Is(err, errWrongVersion):
		conn.Close(closeWrongVersion, "another protocol")
	case errors.Is(err, errStopping):
		conn.Close(websocket.StatusGoingAway, "the server is stopping")
	case errors.Is(err, errRunnerGone):
		// Computers come and go. That's no problem of ours.
	case database.Unavailable(err) || errors.Is(err, context.DeadlineExceeded):
		conn.Close(websocket.StatusInternalError, databaseMessage)
	default:
		slog.Error("runner connection", "error", err)
		conn.Close(websocket.StatusInternalError, "something went wrong")
	}
}

// serveRunner talks to a runner until something ends the connection, and returns the reason.
func (s server) serveRunner(ctx context.Context, conn *websocket.Conn, computer computers.Known, signals <-chan struct{}) error {
	received, lost := make(chan api.RunnerMessage), make(chan error, 1)
	go func() {
		for limit := sendLimit; ; limit = s.silence { // the greeting must come soon
			message, err := readRunner(ctx, conn, limit)
			if err != nil {
				lost <- err
				return
			}
			select {
			case received <- message:
			case <-ctx.Done():
				return
			}
		}
	}()
	first, err := greeting(received, lost, signals)
	if err != nil {
		return err
	}
	if first.Kind == api.Disconnect {
		return s.disconnectItself(ctx, computer)
	}
	if first.Kind != api.Hello || first.Protocol == nil || *first.Protocol != runnerProtocol || first.Computer == nil {
		return errWrongVersion
	}
	online, err := s.goOnline(ctx, computer, computers.Details{
		Name: first.Computer.Name, System: first.Computer.System, Version: first.Computer.Version,
	})
	if online != nil {
		defer func() {
			if err := s.goOffline(ctx, online); err != nil {
				if !database.Unavailable(err) && !errors.Is(err, context.DeadlineExceeded) {
					slog.Error("runner connection", "error", err)
				}
				// Not here, because the runner still waits for a goodbye.
				signals, done := s.events.Subscribe(computer.WorkspaceID)
				go func() {
					defer done()
					s.keepGoingOffline(ctx, online, signals)
				}()
			}
		}()
	}
	if errors.Is(err, computers.ErrBadDetails) {
		return errWrongVersion
	}
	if err != nil {
		return err
	}
	if err := sendRunner(ctx, conn, api.Welcome); err != nil {
		return err
	}
	// The runner asks by itself after the greeting, and every 30 seconds. This only makes it faster.
	var last string
	hint := func() error {
		now, err := s.hint(ctx, computer)
		if err != nil || now == last {
			return err
		}
		if last = now; now == "" {
			return nil
		}
		return sendRunner(ctx, conn, api.Work)
	}
	beat := time.NewTicker(s.beat)
	defer beat.Stop()
	for {
		select {
		case <-online.TakenOver():
			return errTakenOver
		case <-online.LookAgain():
			if err := sendRunner(ctx, conn, api.Check); err != nil {
				return err
			}
		case _, open := <-signals:
			if !open {
				return errStopping
			}
			if err := s.check(ctx, conn, online); err != nil {
				return err
			}
			if err := hint(); err != nil {
				return err
			}
		case message := <-received:
			if message.Kind == api.Disconnect {
				return s.disconnectItself(ctx, computer)
			}
		case err := <-lost:
			return err
		case <-beat.C:
			if err := sendRunner(ctx, conn, api.Beat); err != nil {
				return err
			}
			if err := s.seen(ctx, online); err != nil {
				return err
			}
			if err := s.check(ctx, conn, online); err != nil { // in case that a signal was lost
				return err
			}
		}
	}
}

// greeting waits for the first message. Until then nothing is online, so when the server stops, it
// needs no goodbye. That could take a while with a runner that says nothing.
func greeting(received <-chan api.RunnerMessage, lost <-chan error, signals <-chan struct{}) (api.RunnerMessage, error) {
	for {
		select {
		case message := <-received:
			return message, nil
		case err := <-lost:
			return api.RunnerMessage{}, err
		case _, open := <-signals:
			if !open {
				return api.RunnerMessage{}, errRunnerGone
			}
		}
	}
}

// The database can go silent without any error. Meanwhile nobody would notice that the computer was
// disconnected. So each question to it has a limit, and after that the connection ends.

func (s server) goOnline(ctx context.Context, computer computers.Known, today computers.Details) (*computers.Connection, error) {
	ctx, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	return s.computers.GoOnline(ctx, computer, today)
}

// check ends the connection if the key no longer works. It also tells the runner about approvals that
// were taken back on the page, again each time until the runner has removed them.
func (s server) check(ctx context.Context, conn *websocket.Conn, online *computers.Connection) error {
	asking, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	removed, err := online.Check(asking)
	if err != nil || !removed {
		return err
	}
	return sendRunner(ctx, conn, api.Folders)
}

func (s server) hint(ctx context.Context, computer computers.Known) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	work, err := s.runs.Hint(ctx, computer)
	if err != nil {
		return "", err
	}
	questions, err := s.answers.Hint(ctx, computer)
	if err != nil || work == "" && questions == "" {
		return "", err
	}
	return work + " " + questions, nil
}

func (s server) seen(ctx context.Context, online *computers.Connection) error {
	ctx, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	return online.Seen(ctx)
}

// goOffline works after the end of the request too, because this must still be saved.
func (s server) goOffline(ctx context.Context, online *computers.Connection) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.patience)
	defer cancel()
	return online.Close(ctx)
}

// keepGoingOffline tries again until it is saved or the server stops. Until then, open pages may
// show the computer as online.
func (s server) keepGoingOffline(ctx context.Context, online *computers.Connection, signals <-chan struct{}) {
	for pause := time.Second; ; pause = min(2*pause, 30*time.Second) {
		again := time.After(pause)
		for waiting := true; waiting; {
			select {
			case <-again:
				waiting = false
			case _, open := <-signals:
				if !open {
					return
				}
			}
		}
		if s.goOffline(ctx, online) == nil {
			return
		}
	}
}

func (s server) disconnectItself(ctx context.Context, computer computers.Known) error {
	ctx, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	if err := s.computers.DisconnectItself(ctx, computer); err != nil {
		return err
	}
	return computers.ErrDisconnected
}

// readRunner waits for the next message, but not longer than limit.
func readRunner(ctx context.Context, conn *websocket.Conn, limit time.Duration) (message api.RunnerMessage, err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		return message, errors.Join(errRunnerGone, err)
	}
	if json.Unmarshal(data, &message) != nil {
		return message, errWrongVersion
	}
	return message, nil
}

func sendRunner(ctx context.Context, conn *websocket.Conn, kind api.RunnerMessageKind) error {
	data, err := json.Marshal(api.RunnerMessage{Kind: kind})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		return errors.Join(errRunnerGone, err)
	}
	return nil
}

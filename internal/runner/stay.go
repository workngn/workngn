package runner

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/api"
	"workbench/internal/buildinfo"
)

const protocol = 1 // of the messages on the connection

// Timing says how the runner stays online.
type Timing struct {
	Beat         time.Duration // between our signs of life
	Silence      time.Duration // without one from the server, the connection is lost
	Pause        time.Duration // before connecting again. It doubles each time
	LongestPause time.Duration
}

var normal = Timing{Beat: 25 * time.Second, Silence: time.Minute, Pause: time.Second, LongestPause: 10 * time.Second}

// The server's reasons for ending the connection for good.
const (
	closeTakenOver    websocket.StatusCode = 4409
	closeDisconnected websocket.StatusCode = 4410
	closeWrongVersion websocket.StatusCode = 4426
)

// Run goes online again, for example after a restart.
func (r *Runner) Run(ctx context.Context) error {
	if err := r.clearCodexLogins(false); err != nil {
		return err
	}
	unlock, err := r.store.lock()
	if err != nil {
		return err
	}
	defer unlock()
	computer, err := r.store.load()
	switch {
	case err != nil:
		return err
	case computer == nil:
		return notConnected()
	case computer.Unfinished:
		return ending{"unfinished", "the last try to connect isn't finished. Run: " + ProgramName() + " connect " + computer.Server}
	}
	return r.stay(ctx, *computer)
}

// stay keeps this computer online until Ctrl+C or until the server ends it for good. After every
// other loss, it connects again. The caller holds the lock.
func (r *Runner) stay(ctx context.Context, computer saved) error {
	server := r.serverAt(computer.Server, computer.Key)
	wait := r.startWork(ctx, server)
	defer wait()
	online := "Online. Keep this window open. Ctrl+C goes offline.\n"
	told := "" // what we said last about the lost connection
	for failures := 0; ; failures++ {
		// disconnect works in another window, even without the server. Then this one must stop too.
		if r.goneFromFile(computer) {
			return errOtherWindow
		}
		err := r.once(ctx, server, computer, func() {
			r.say("%s", online)
			r.tell("online", nil)
			online, told, failures = "Online again.\n", "", 0
		})
		if ctx.Err() != nil {
			r.say("\nOffline. To go online again, run: %s run\n", ProgramName())
			return nil
		}
		switch code := websocket.CloseStatus(err); {
		case errors.Is(err, errOtherWindow):
			return err
		case code == closeDisconnected || refusedWith(err, api.ComputerDisconnected):
			if err := r.store.forget(computer.Key); err != nil {
				return err
			}
			r.clearDisconnectedLogins()
			if saysNotMember(err) {
				return ending{"notMember", "this computer was disconnected, because you aren't in the workspace " + quoted(computer.Workspace) + " any more. To connect it again, join with a new invite link, and then run: " + ProgramName() + " connect <address>"}
			}
			return ending{"disconnected", "this computer was disconnected. To connect it again, run: " + ProgramName() + " connect <address>"}
		case code == closeTakenOver:
			return ending{"takenOver", "this computer went online somewhere else, so this window stops. Was its key copied? If you don't know why, run: " + ProgramName() + " disconnect"}
		case code == closeWrongVersion:
			return ending{"wrongVersion", "this runner and the server don't understand each other. Update the older one"}
		case refusedWith(err, api.UnknownKey):
			return unknownComputer()
		}
		problem := "Check your network connection or VPN. If the server moved, check its new address under Computers."
		var advice networkAdvice
		if errors.As(err, &advice) {
			problem = Sentence(advice)
		}
		if problem != told {
			r.warn("No connection to the server. Trying again until it answers. %s\n", problem)
			r.tell("offline", fields{"text": problem})
			told = problem
		}
		// Half of the pause is random, so that not every computer comes back at the same moment.
		pause := min(r.Timing.Pause<<min(failures, 10), r.Timing.LongestPause)
		select {
		case <-ctx.Done():
		case <-time.After(pause/2 + rand.N(pause/2)):
		}
	}
}

// notMember is what the server says if it disconnected a computer because its owner was removed or left.
const notMember = "The owner of this computer isn't in the workspace any more."

func saysNotMember(err error) bool {
	var closed websocket.CloseError
	var no refusal
	return errors.As(err, &closed) && closed.Reason == notMember || errors.As(err, &no) && no.text == notMember
}

func unknownComputer() error {
	return inTerminal{errors.New("the server doesn't know this computer. Check with the person who runs the server"),
		"If it's no mistake, run " + ProgramName() + " disconnect and then " + ProgramName() + " connect <address>."}
}

func notConnected() ending {
	return ending{"notConnected", "this computer isn't connected to a workspace. Run: " + ProgramName() + " connect <address>"}
}

var errOtherWindow = ending{"disconnected", "this computer was disconnected in another window"}

func (r *Runner) goneFromFile(computer saved) bool {
	now, err := r.store.load()
	return err == nil && (now == nil || now.Key.reveal() != computer.Key.reveal())
}

// once is online for as long as one connection lasts, and returns why it ended.
func (r *Runner) once(ctx context.Context, server server, computer saved, welcomed func()) error {
	conn, err := server.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	version := protocol
	today := api.NewPairing{Name: computerName(), System: system(), Version: buildinfo.Version}
	if err := send(ctx, conn, r.limit, api.RunnerMessage{Kind: api.Hello, Protocol: &version, Computer: &today}); err != nil {
		return err
	}
	if message, err := receive(ctx, conn, r.limit); err != nil {
		return err
	} else if message.Kind != api.Welcome {
		return errNotWorkbench
	}
	welcomed()
	r.wakeUp()

	reading, stop := context.WithCancel(context.WithoutCancel(ctx)) // so that we can still say goodbye
	defer stop()
	lost := make(chan error, 1)
	look := make(chan struct{}, 1)
	look <- struct{}{} // the server may have an old list of the folders
	check := make(chan struct{}, 1)
	check <- struct{}{} // something may have been installed since
	connected := watchFile(reading, r.connectedPath(), min(r.Timing.Beat, 2*time.Second))
	var chosen <-chan struct{} // never, if this runner can't start OpenCode
	if r.openCodeOn {
		chosen = watchFile(reading, r.openCodeAIPath(), min(r.Timing.Beat, 2*time.Second))
	}
	go func() {
		for {
			message, err := receive(reading, conn, r.Timing.Silence)
			if err != nil {
				lost <- err
				return
			}
			switch message.Kind {
			case api.Work:
				r.wakeUp()
			case api.Folders:
				select {
				case look <- struct{}{}:
				default: // it is about to look anyway
				}
			case api.Check:
				select {
				case check <- struct{}{}:
				default: // it is about to check anyway
				}
			}
		}
	}()
	var beside sync.WaitGroup
	defer beside.Wait()
	defer stop() // before waiting
	beside.Go(func() { r.keepFolders(reading, computer, look) })
	beside.Go(func() { r.keepTools(reading, computer, check) })
	beside.Go(func() {
		for {
			select {
			case <-reading.Done():
				return
			case <-chosen: // another AI service for OpenCode, so the page should know it
			case <-connected: // agents may use other coding tools now
			case <-r.begins: // a coding tool may have updated itself since
			}
			select {
			case check <- struct{}{}:
			default: // it is about to check anyway
			}
		}
	})
	ticker := time.NewTicker(r.Timing.Beat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return ctx.Err()
		case err := <-lost:
			return err
		case <-ticker.C:
			// If disconnect couldn't reach the server, nobody else tells this window.
			if r.goneFromFile(computer) {
				conn.Close(websocket.StatusNormalClosure, "")
				return errOtherWindow
			}
			if err := send(ctx, conn, r.limit, api.RunnerMessage{Kind: api.Beat}); err != nil {
				return err
			}
		}
	}
}

// wakeUp makes the worker ask at once. If it will do so anyway, or doesn't exist, nothing happens.
func (r *Runner) wakeUp() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// keepFolders sends the list of approved folders whenever the server asks, and removes what was taken
// back on the page. It is apart from the signs of life, so a slow answer can't end the connection.
func (r *Runner) keepFolders(ctx context.Context, computer saved, look <-chan struct{}) {
	var again <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-look:
		case <-again:
		}
		again = nil
		if errors.Join(r.syncFolders(ctx, computer), r.syncPrograms(ctx, computer)) != nil {
			again = time.After(r.Timing.Silence)
		}
	}
}

// Remove unused sign-ins only after forgetting the connection. Another window
// may have connected again while we waited for the server.
func (r *Runner) clearDisconnectedLogins() {
	if now, err := r.store.load(); err != nil || now != nil {
		return
	}
	if err := r.clearCodexLogins(true); err != nil {
		r.warn("Couldn't remove unused Codex sign-ins. Before reconnecting, run %s disconnect again to retry.\n", ProgramName())
	}
}

// Disconnect ends the connection for good. It works while another window is online, and also if
// the server doesn't answer. Then it only disconnects locally.
func (r *Runner) Disconnect(ctx context.Context) error {
	if err := r.store.cleanUp(); err != nil {
		return err
	}
	computer, err := r.store.load()
	if err != nil {
		return err
	}
	if computer == nil {
		r.clearDisconnectedLogins()
		r.say("%s\n", Sentence(notConnected()))
		return nil
	}
	defer r.mentionKey(ctx)
	server := r.serverAt(computer.Server, computer.Key)
	if computer.Unfinished { // perhaps another window waits for the answer right now
		unlock, err := r.store.lock()
		if err != nil {
			return err
		}
		defer unlock()
		r.refuse(ctx, server)
	}
	err = server.disconnect(ctx)
	if err := r.store.forget(computer.Key); err != nil {
		return err
	}
	r.clearDisconnectedLogins()
	if websocket.CloseStatus(err) == closeDisconnected || refusedWith(err, api.ComputerDisconnected) || refusedWith(err, api.UnknownKey) {
		r.say("Disconnected from %s.\n", computer.Server)
		return nil
	}
	r.say("The connection was removed from this computer.\n")
	r.warn("We couldn't confirm that %s disconnected it.\nCheck the workspace %s. If it still lists this computer, disconnect it there.\n", computer.Server, quoted(computer.Workspace))
	return nil
}

func (s server) disconnect(ctx context.Context) error {
	conn, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	if err := send(ctx, conn, s.client.Timeout, api.RunnerMessage{Kind: api.Disconnect}); err != nil {
		return err
	}
	_, err = receive(ctx, conn, s.client.Timeout)
	return err
}

func send(ctx context.Context, conn *websocket.Conn, limit time.Duration, message api.RunnerMessage) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}

func receive(ctx context.Context, conn *websocket.Conn, limit time.Duration) (message api.RunnerMessage, err error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err == nil && json.Unmarshal(data, &message) != nil {
		err = errNotWorkbench
	}
	return message, err
}

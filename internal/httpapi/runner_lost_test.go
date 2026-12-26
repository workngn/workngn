package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/answers"
	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/runner"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// These tests cut connections and kill programs, 20 times each. The real server and the real runner
// take part, only with shorter times. Nothing waits for a fixed time: a limit only makes a broken
// test fail.

const rounds = 20

func hurry(s *server) { s.silence = 600 * time.Millisecond }

const quickBeat = 100 * time.Millisecond

var quickRunner = runner.Timing{Beat: quickBeat, Silence: 600 * time.Millisecond, Pause: 10 * time.Millisecond, LongestPause: 100 * time.Millisecond}

// TestMain also plays the programs that the tests kill.
func TestMain(m *testing.M) {
	switch os.Getenv("WORKBENCH_TEST_PLAYS") {
	case "server":
		playServer(os.Getenv("WORKBENCH_TEST_DATABASE"))
	case "runner":
		playRunner()
	default:
		result := m.Run()
		reportCoverage()
		os.Exit(result)
	}
}

func playServer(address string) {
	pool, err := database.Open(context.Background(), address)
	if err != nil {
		panic(err)
	}
	log, people := events.New(pool), accounts.New(pool, false)
	machines := computers.New(pool, log, people)
	settings := server{
		db: pool, accounts: people, workspaces: workspaces.New(pool, log), channels: channels.New(pool, log),
		messages: messages.New(pool, log), events: log, computers: machines, agents: agents.New(pool, log, machines),
		version: "test", beat: quickBeat, patience: 5 * time.Second, runs: runs.New(pool, log, tickets.Rights{}), answers: answers.New(pool, log),
	}
	hurry(&settings)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Println(listener.Addr())
	panic(http.Serve(listener, settings.handler()))
}

func playRunner() {
	r, err := runner.New(os.Stdin, os.Stdout)
	if err != nil {
		panic(err)
	}
	r.Timing = quickRunner
	if err := r.Run(context.Background()); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func TestLostConnections(t *testing.T) {
	ana, _, acme, _ := twoInAcmeWith(t, quickBeat, hurry)
	relay := newRelay(t, ana.address)
	computer := ana.connected(acme)
	window := computer.runHere(t, relay.address)
	window.waitForTimes("Online", 1)
	for round := range rounds {
		relay.cut()
		window.waitForTimes("Online", 2*round+2)
		ana.waitForStatus(acme, computer.id, api.ComputerStatusOnline)
		relay.freeze() // the cable is pulled. Nobody gets told
		ana.waitForStatus(acme, computer.id, api.ComputerStatusOffline)
		relay.unfreeze()
		window.waitForTimes("Online", 2*round+3)
		ana.waitForStatus(acme, computer.id, api.ComputerStatusOnline)
	}
	ana.expect("DELETE", acme+"/computers/"+computer.id, "", 204, "")
	window.waitForTimes("was disconnected", 1)
}

func TestKilledRunners(t *testing.T) {
	ana, _, acme, _ := twoInAcmeWith(t, quickBeat, hurry)
	computer := ana.connected(acme)
	home := t.TempDir()
	computer.saveIn(t, home, ana.address)
	for range rounds {
		program, _ := play(t, "runner", "HOME="+home)
		ana.waitForStatus(acme, computer.id, api.ComputerStatusOnline)
		program.Process.Kill() // it can't say goodbye, or give back the lock
		ana.waitForStatus(acme, computer.id, api.ComputerStatusOffline)
		program.Wait()
	}
}

func TestKilledServers(t *testing.T) {
	ana, _, acme, _ := twoInAcmeWith(t, quickBeat, hurry)
	computer := ana.connected(acme)
	relay := newRelay(t, "")
	window := computer.runHere(t, relay.address)
	database := "WORKBENCH_TEST_DATABASE=" + ana.pool.Config().ConnString()
	for round := range rounds {
		program, address := play(t, "server", database)
		ana.address = "http://" + address
		// The runner can't reach this server yet. So it must not believe that the computer is still online.
		if one := ana.computers(acme)[0]; one.Status != api.ComputerStatusOffline || time.Since(one.LastSeenAt) > time.Minute {
			t.Fatalf("round %d: %+v", round, one)
		}
		relay.leadTo(address)
		window.waitForTimes("Online", round+1)
		ana.waitForStatus(acme, computer.id, api.ComputerStatusOnline)
		program.Process.Kill()
		program.Wait()
		relay.leadTo("")
	}
}

// play starts this test program again, as a server or a runner, and returns the first line it prints.
func play(t *testing.T, part string, settings ...string) (*exec.Cmd, string) {
	t.Helper()
	program := exec.Command(os.Args[0])
	program.Env = append([]string{"WORKBENCH_TEST_PLAYS=" + part, "PATH=" + os.Getenv("PATH")}, settings...)
	out, err := program.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	program.Stderr = os.Stderr
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { program.Process.Kill(); program.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("the %s ended: %v", part, err)
	}
	return program, strings.TrimSpace(line)
}

func (b *browser) waitForStatus(workspace, id string, want api.ComputerStatus) {
	b.t.Helper()
	for start := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		for _, one := range b.computers(workspace) {
			if one.Id == id && one.Status == want {
				return
			}
		}
		if time.Since(start) > time.Minute {
			b.t.Fatalf("the computer never was %s", want)
		}
	}
}

// saveIn writes the runner's file, as if this computer had connected with the real runner.
func (c *computer) saveIn(t *testing.T, home, address string) {
	t.Helper()
	text, _ := json.Marshal(map[string]string{"server": address, "computer": "Anas-MacBook", "workspace": "Acme", "key": c.key})
	for _, folder := range []string{"Library/Application Support", ".config"} { // macOS and Linux
		folder = filepath.Join(home, folder, "workbench-runner")
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "computer.json"), text, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// runHere starts the real runner inside this test, with the settings folder of a temporary home.
func (c *computer) runHere(t *testing.T, address string) *window {
	home := t.TempDir()
	c.saveIn(t, home, address)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	window := &window{t: t}
	r, err := runner.New(strings.NewReader(""), window)
	if err != nil {
		t.Fatal(err)
	}
	r.Timing = quickRunner
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := r.Run(ctx); err != nil {
			fmt.Fprintln(window, err)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return window
}

// window keeps what a runner prints.
type window struct {
	t    *testing.T
	mu   sync.Mutex
	text strings.Builder
}

func (w *window) Write(text []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.Write(text)
}

func (w *window) waitForTimes(text string, times int) {
	w.t.Helper()
	for start := time.Now(); ; time.Sleep(time.Millisecond) {
		w.mu.Lock()
		all := w.text.String()
		w.mu.Unlock()
		if strings.Count(all, text) >= times {
			return
		}
		if time.Since(start) > time.Minute {
			w.t.Fatalf("%q isn't there %d times: %s", text, times, all)
		}
	}
}

// relay stands between the runner and the server, like a network that can fail.
type relay struct {
	address string

	mu     sync.Mutex
	target string        // empty: nobody answers
	frozen chan struct{} // closed while everything passes
	conns  map[net.Conn]bool
}

func newRelay(t *testing.T, target string) *relay {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &relay{address: "http://" + listener.Addr().String(), target: strings.TrimPrefix(target, "http://"), frozen: make(chan struct{}), conns: map[net.Conn]bool{}}
	close(r.frozen)
	t.Cleanup(func() { listener.Close(); r.cut() })
	go func() {
		for {
			here, err := listener.Accept()
			if err != nil {
				return
			}
			go r.pass(here)
		}
	}()
	return r
}

func (r *relay) pass(here net.Conn) {
	r.mu.Lock()
	target := r.target
	r.mu.Unlock()
	there, err := net.Dial("tcp", target)
	if target == "" || err != nil {
		here.Close()
		return
	}
	r.mu.Lock()
	r.conns[here], r.conns[there] = true, true
	r.mu.Unlock()
	copy := func(to, from net.Conn) {
		defer to.Close()
		defer from.Close()
		for part := make([]byte, 4096); ; {
			n, err := from.Read(part)
			r.mu.Lock()
			frozen := r.frozen
			r.mu.Unlock()
			<-frozen
			if _, writing := to.Write(part[:n]); err != nil || writing != nil {
				return
			}
		}
	}
	go copy(here, there)
	copy(there, here)
}

func (r *relay) leadTo(target string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.target = target
}

// cut ends every connection. New ones work at once.
func (r *relay) cut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for conn := range r.conns {
		conn.Close()
	}
	clear(r.conns)
}

func (r *relay) freeze() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frozen = make(chan struct{})
}

func (r *relay) unfreeze() {
	r.mu.Lock()
	defer r.mu.Unlock()
	close(r.frozen)
}

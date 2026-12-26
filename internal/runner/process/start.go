//go:build darwin || linux

package process

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Running is a started program. Read Stdout and Stderr until they end, then call Wait.
type Running struct {
	Stdin          io.WriteCloser
	Stdout, Stderr io.Reader

	grace  time.Duration
	helper *exec.Cmd

	mu     sync.Mutex
	orders *os.File
	done   chan struct{}
	end    End
}

// Start starts the program under a helper. Before that, it writes the record, so after a crash
// nobody can believe that the run never started.
func Start(c Command) (*Running, error) {
	if len(c.Helper) == 0 || c.Run == "" || !filepath.IsAbs(c.Path) || !filepath.IsAbs(c.Record) || !filepath.IsAbs(c.Folder) {
		return nil, errors.New("process: a helper, a run and absolute paths are needed")
	}
	if c.Longest <= 0 {
		return nil, errors.New("process: a run needs a time limit")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if c.Path, c.Args, err = c.Area.Around(home, c.Path, c.Args); err != nil {
		return nil, err
	}
	order, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	// Before the record, so that the person can close some programs and try again.
	if _, _, err := roomNow(); err != nil {
		return nil, fmt.Errorf("couldn't start %s: %w", filepath.Base(c.Path), err)
	}
	if err := create(c.Record, record{Run: c.Run}); err != nil {
		return nil, err
	}

	var ours, theirs [5]*os.File // orders, news, stdin, stdout, stderr
	defer func() {
		for _, file := range theirs {
			file.Close()
		}
	}()
	never := true // whether we know that the program never started, so that someone may try again
	fail := func(err error) (*Running, error) {
		for _, file := range ours {
			file.Close()
		}
		if never {
			os.Remove(c.Record)
		}
		return nil, err
	}
	for i := range ours {
		read, write, err := os.Pipe()
		if err != nil {
			return fail(err)
		}
		if i == 0 || i == 2 {
			ours[i], theirs[i] = write, read
		} else {
			ours[i], theirs[i] = read, write
		}
	}

	helper := exec.Command(c.Helper[0], c.Helper[1:]...)
	helper.Env = []string{} // it needs nothing, and ps could show it
	helper.ExtraFiles = theirs[:]
	// Away from the terminal: Ctrl+C there is for the runner, and the agent's commands can't read
	// what the person types.
	helper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := helper.Start(); errors.Is(err, syscall.EAGAIN) {
		return fail(ErrTooMany)
	} else if err != nil {
		return fail(err)
	}
	never = false
	for _, file := range theirs {
		file.Close()
	}
	stdout, stderr := &output{file: ours[3]}, &output{file: ours[4]}
	r := &Running{Stdin: ours[2], Stdout: stdout, Stderr: stderr, orders: ours[0], grace: c.Grace, helper: helper, done: make(chan struct{})}
	started := make(chan error, 1)
	go func() {
		defer close(r.done)
		defer func() { stdout.ended(); stderr.ended() }()
		lost := true
		from := json.NewDecoder(ours[1])
		for {
			var n news
			if from.Decode(&n) != nil {
				break
			}
			switch {
			case n.Error != "":
				problem := errors.New(n.Error)
				if n.Error == ErrTooMany.Error() {
					problem = ErrTooMany
				}
				lost, never = false, true
				started <- fmt.Errorf("couldn't start %s: %w", filepath.Base(c.Path), problem)
			case n.Started:
				started <- nil
			case n.End != nil:
				r.end, lost = *n.End, false
			}
		}
		ours[1].Close()
		helper.Wait()
		if lost {
			left, err := CleanUp(c.Record)
			if err != nil {
				left = append(left, Process{Name: "unknown: " + err.Error()})
			}
			r.end = End{Code: -1, HelperLost: true, Left: left}
			select {
			case started <- ErrHelperLost:
			default:
			}
		}
	}()
	r.orders.Write(append(order, '\n')) // if this fails, the helper is gone, and we hear it below
	if err := <-started; err != nil {
		r.Kill()
		<-r.done
		return fail(err)
	}
	return r, nil
}

// How long the helper may take to end the family, before we do it ourselves. It can be frozen, and an
// agent could even try that on purpose.
var patience = 8 * time.Second

// replaceHelper ends a helper that doesn't do its work in time. We then clean up as after a crash.
func (r *Running) replaceHelper(after time.Duration) {
	select {
	case <-r.done:
	default:
		time.AfterFunc(after, func() {
			select {
			case <-r.done:
			default:
				r.helper.Process.Kill() // after Wait, this does nothing, so it never meets a stranger
			}
		})
	}
}

// Stop asks the program to end. After the grace time, the helper ends the family by force.
func (r *Running) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.orders != nil {
		io.WriteString(r.orders, stopOrder+"\n")
		r.replaceHelper(r.grace + patience)
	}
}

// Kill ends the family by force, now.
func (r *Running) Kill() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.orders != nil {
		r.orders.Close()
		r.orders = nil
		r.replaceHelper(patience)
	}
}

// Wait returns when the family is gone.
func (r *Running) Wait() End {
	<-r.done
	r.Kill() // only closes the pipe now
	return r.end
}

// SignalHelper sends a signal to the helper of a record, if it's still the same program. The first real
// runs use it to see what happens then.
func SignalHelper(path string, signal syscall.Signal) error {
	r, err := load(path)
	if err != nil {
		return err
	}
	if r.Helper == nil || r.Helper.PID <= 1 {
		return errors.New("this run has no helper")
	}
	p, ok, err := find(r.Helper.PID)
	if err != nil {
		return err
	}
	if !ok || !p.same(*r.Helper) {
		return errors.New("the helper doesn't run any more")
	}
	return kill(p.PID, signal)
}

// CleanUp ends whatever a record's run left behind, for example after a crash, and returns what
// still runs. It ends only programs that are the same as in the record, or belong to them. While
// anything is left, call it again later, and don't touch the copy.
func CleanUp(path string) (left []Process, err error) {
	r, err := load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("couldn't read what a run left behind: %w", err)
	}
	if r.Boot != "" && boot() != "" && r.Boot != boot() {
		return nil, nil // the computer has started again since, so nothing of this run is left
	}
	if r.Boot == "" || boot() == "" {
		// We can't know whether the numbers are still the same ones, so they prove nothing.
		r.Since = 0
		if r.Helper != nil {
			r.Helper.Birth = 0
		}
		for i := range r.Family {
			r.Family[i].Birth = 0
		}
	}
	if r.Run == "" {
		return nil, errors.New("the list of a run doesn't say which run it is")
	}
	var helper Process
	if r.Helper != nil && r.Helper.PID > 1 {
		helper = *r.Helper
	}
	family := newFamily(r.Run, helper, r.Family...)
	family.since = r.Since
	if helper.PID > 1 {
		p, ok, err := find(helper.PID)
		if err != nil {
			return nil, err
		}
		if ok && p.same(helper) {
			all, err := table()
			if err != nil {
				return nil, err
			}
			family.look(all) // while it lives, it proves that the session is the run's
			family.signal(p, byNumber(all), syscall.SIGKILL)
		}
	}
	left = family.endAll(r.Folders, r.Since)
	if len(left) == 0 {
		// Every number is given out again some day, so a finished run must not name any.
		r.Helper, r.Family = nil, nil
	} else {
		// The next look needs the same proofs. Those that we only named must not get into the family.
		for _, p := range family.list() {
			if !slices.ContainsFunc(r.Family, p.same) {
				r.Family = append(r.Family, p)
			}
		}
	}
	return left, save(path, r)
}

// How much can still be waiting in a pipe when everyone is gone.
const mostWaiting = 1 << 20

// output reads what the program writes. A program that got away could keep the pipe open for ever.
// So when the run is over, output reads only what is already waiting.
type output struct {
	file *os.File
	over atomic.Bool
	rest int // bytes read since then
	late int // how often nothing came since then
}

func (o *output) Read(p []byte) (int, error) {
	for {
		over := o.over.Load()
		if over {
			if o.rest >= mostWaiting {
				return 0, io.EOF
			}
			o.file.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		}
		n, err := o.file.Read(p)
		if over {
			o.rest += n
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			// The first time can be ended waking us up, and not a sign that the pipe is empty.
			if over {
				o.late++
			}
			if n == 0 && o.late < 2 {
				continue
			}
			err = io.EOF
		}
		if err != nil && n == 0 {
			o.file.Close()
			return 0, io.EOF
		}
		return n, nil
	}
}

func (o *output) ended() {
	o.over.Store(true)
	o.file.SetReadDeadline(time.Now())
}

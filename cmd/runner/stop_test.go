//go:build darwin || linux

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner"
)

// Somebody presses Stop while our own program is about to turn into the agent's. The stop comes only once, so it has to
// end the program right there. To hold it in that moment, its start fails, and nobody reads the complaint about that.
func TestAStopDuringTheStartCounts(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	read, full, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	full.SetWriteDeadline(time.Now().Add(500 * time.Millisecond)) // it returns when nothing fits in any more
	if _, err := full.Write(make([]byte, 1<<22)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("the pipe takes everything:", err)
	}
	program := exec.Command(self, runner.HelperCommand)
	program.Env = []string{`WORKBENCH_LAUNCH={"Path":"/not/there","Limit":200}`}
	program.Stderr = full
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	full.Close()
	ended := make(chan error, 1)
	go func() { ended <- program.Wait() }()
	select {
	case err := <-ended:
		t.Fatal("it ended by itself, so this tests nothing:", err)
	case <-time.After(2 * time.Second):
	}
	program.Process.Signal(os.Interrupt)
	select {
	case <-ended:
		if how := program.ProcessState.Sys().(syscall.WaitStatus); !how.Signaled() || how.Signal() != syscall.SIGINT {
			t.Error("it ended in another way:", program.ProcessState)
		}
	case <-time.After(10 * time.Second):
		program.Process.Kill()
		<-ended
		t.Error("the stop was lost")
	}
}

// Somebody closes the window or the SSH connection in which the runner is. It ends as with Ctrl+C, and not in the middle
// of everything. With nohup, it goes on.
func TestTheTerminalCloses(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, goesOn := range []bool{false, true} {
		asked, stop := make(chan struct{}, 10), make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			asked <- struct{}{}
			<-stop
		}))
		words := []string{self, "connect", server.URL}
		if goesOn {
			words = append([]string{"nohup"}, words...)
		}
		program := exec.Command(words[0], words[1:]...)
		program.Env = []string{"AS_RUNNER=yes", "HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH")}
		if err := program.Start(); err != nil {
			t.Fatal(err)
		}
		<-asked
		program.Process.Signal(syscall.SIGHUP)
		ended := make(chan struct{})
		go func() { program.Wait(); close(ended) }()
		select {
		case <-ended:
			if how := program.ProcessState.Sys().(syscall.WaitStatus); goesOn || how.Signaled() {
				t.Errorf("nohup: %v, and it ended: %v", goesOn, program.ProcessState)
			}
		case <-time.After(2 * time.Second):
			if !goesOn {
				t.Error("it goes on without a window")
			}
			program.Process.Kill()
			<-ended
		}
		close(stop)
		server.Close()
	}
}

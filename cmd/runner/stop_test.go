//go:build darwin || linux

package main

import (
	"errors"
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

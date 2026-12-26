package porttest

import (
	"net"
	"os/exec"
	"strconv"
	"sync"
	"testing"
)

// Other tests start programs meanwhile. A new program has a copy of everything that is open here, until it really begins.
func TestFreeWhileProgramsStart(t *testing.T) {
	var programs sync.WaitGroup
	done := make(chan struct{})
	for range 4 {
		programs.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					_ = exec.Command("true").Run()
				}
			}
		})
	}
	defer programs.Wait()
	defer close(done)
	seen := map[int]bool{}
	for range 500 {
		port := Free(t)
		if seen[port] {
			t.Fatalf("%d came twice", port)
		}
		seen[port] = true
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		listener.Close()
	}
}

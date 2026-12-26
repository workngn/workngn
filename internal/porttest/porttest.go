// Package porttest gives ports to tests that start a program of their own.
package porttest

import (
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
)

// The system gives ports to any program that asks: from 32768 on Linux, and from 49152 on a Mac. One that it gave to a
// test and got back can go to somebody else at any moment. So ours are below, and beside those of scripts/ports.sh.
const first, count = 26000, 6000

var next atomic.Int64

// Free returns a port that nobody uses, and that no other test of this program gets.
func Free(t *testing.T) int {
	t.Helper()
	for range count {
		// Tests of several packages run at once, so each program begins elsewhere.
		port := first + (os.Getpid()*97+int(next.Add(1)))%count
		if listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
			listener.Close()
			return port
		}
	}
	t.Fatal("no port is free")
	return 0
}

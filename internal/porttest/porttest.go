// Package porttest gives ports to tests that start a program of their own.
package porttest

import (
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// The system gives ports to any program that asks: from 32768 on Linux, and from 49152 on a Mac. One that it gave to a
// test and got back can go to somebody else at any moment. So ours are below, and beside those of scripts/ports.sh.
// Each has a guard, which is the port 3000 above it.
const first, count = 26000, 3000

var next atomic.Int64

// Free returns a port that nobody uses, and that no other test gets until this one ends.
//
// It never listens at the port itself, not even for a moment. If another test starts a program just then, the new
// process holds a copy of all that is open here until it really begins, and the port stays taken although it was closed.
func Free(t *testing.T) int {
	t.Helper()
	for range count {
		// Tests of several packages run at once, so each program begins elsewhere.
		port := first + (os.Getpid()*97+int(next.Add(1)))%count
		guard, err := net.Listen("tcp", address(port+count))
		if err != nil {
			continue
		}
		if conn, err := net.DialTimeout("tcp", address(port), time.Second); err == nil {
			conn.Close()
			guard.Close()
			continue
		}
		t.Cleanup(func() { guard.Close() })
		return port
	}
	t.Fatal("no port is free")
	return 0
}

func address(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }

package httpapi

import (
	"bytes"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"workbench/internal/aitest"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/secrets"
)

// The database can save a change and break off before it says so. Then "Try again" alone would make
// people do it twice, so the answer asks them to look first.
func TestDatabaseBreaksOffAfterSaving(t *testing.T) {
	address, err := url.Parse(dbtest.Ready(t, database.Migrate))
	if err != nil {
		t.Fatal("invalid test database address")
	}
	target := address.Host
	if address.Port() == "" {
		target = address.Hostname() + ":5432"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var lose atomic.Bool
	go func() {
		for {
			here, err := listener.Accept()
			if err != nil {
				return
			}
			there, err := net.Dial("tcp", target)
			if err != nil {
				here.Close()
				return
			}
			var lost atomic.Bool
			go func() {
				defer there.Close()
				for part := make([]byte, 1<<16); ; {
					n, err := here.Read(part)
					if err != nil {
						return
					}
					if bytes.Contains(part[:n], []byte("commit\x00")) && lose.CompareAndSwap(true, false) {
						lost.Store(true)
					}
					there.Write(part[:n])
				}
			}()
			go func() {
				defer here.Close()
				for part := make([]byte, 1<<16); ; {
					n, err := there.Read(part)
					if err != nil || lost.Load() { // it has saved the change
						return
					}
					here.Write(part[:n])
				}
			}()
		}
	}()
	address.Host = listener.Addr().String()
	ana := newBrowserOn(t, address.String(), (&aitest.Server{Key: goodAIKey}).Start(t), secrets.NewKey(), false, 25*time.Second)
	ana.expect("POST", "/api/v1/accounts", anaDetails, 201, "")

	lose.Store(true)
	got := ana.read("POST", "/api/v1/workspaces", `{"name":"Acme"}`)
	if lose.Load() {
		t.Fatal("the answer wasn't lost")
	}
	if !strings.HasPrefix(got, "500 ") || !strings.Contains(got, "may not be saved. Check it, then try again.") {
		t.Errorf("nobody hears that the change can be there: %s", got)
	}
	if list := ana.read("GET", "/api/v1/workspaces", ""); strings.Count(list, `"Acme"`) != 1 {
		t.Errorf("expected one workspace: %s", list)
	}
}

//go:build darwin || linux

package process

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestCheckGone(t *testing.T) {
	t.Parallel()
	stranger := orphan(t)
	old := Process{PID: stranger.Session, Group: stranger.Session, Session: stranger.Session, Started: "long ago", Birth: nobody}
	run := "proof-" + strconv.Itoa(os.Getpid()) // as in recordOf
	damaged := filepath.Join(t.TempDir(), "processes.json")
	if err := os.WriteFile(damaged, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		path, run string
		ok        bool
	}{
		"nobody left":   {recordOf(t, record{}), run, true},
		"never started": {filepath.Join(t.TempDir(), "processes.json"), run, true},
		"wrong path":    {filepath.Join(t.TempDir(), "missing", "processes.json"), run, false},
		"another run":   {recordOf(t, record{}), "another", false},
		"no run":        {recordOf(t, record{}), "", false},
		"damaged":       {damaged, run, false},
		"somebody left": {recordOf(t, record{Family: []Process{old}}), run, false},
	} {
		gone, err := CheckGone(test.path, test.run)
		if (err == nil) != test.ok || gone.Of(run) != test.ok || gone.Of("") || gone.Of("another") {
			t.Errorf("%s: %+v, %v", name, gone, err)
		}
		var still *StillThere
		if errors.As(err, &still) != (name == "somebody left") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if (Gone{}).Of(run) {
		t.Error("an empty proof proves something")
	}
}

// The helper stood still for more than five seconds. Meanwhile, the only known member of a group and the
// parent of someone new ended. We must name that one. Everything is invented, and nobody gets a signal.
func TestAnOldGroupIsNamedAfterAGap(t *testing.T) {
	realTable, realKill, realLabel := table, kill, withLabel
	defer func() { table, kill, withLabel = realTable, realKill, realLabel }()
	kill = func(int, syscall.Signal) error { return nil }
	withLabel = func([]Process, string) ([]Process, error) { return nil, nil }
	b := 1 << 30
	helper := Process{PID: b, Group: b, Session: b, Started: "x", Birth: nobody}
	a := Process{PID: b + 1, Parent: 1, Group: b + 1, Session: b + 1, Started: "x", Birth: nobody + 1, Mother: nobody}
	c := Process{PID: b + 3, Parent: 1, Group: b + 1, Session: b + 1, Started: "x", Birth: nobody + 3, Mother: nobody + 2}
	f := newFamily("nobody", helper)
	f.add(a)
	f.look([]Process{helper, a})
	f.last = f.last.Add(-recent - time.Second)
	table = func() ([]Process, error) { return []Process{helper, c}, nil }
	if left := f.endAll(nil, nobody); len(left) != 1 || !left[0].same(c) {
		t.Errorf("%+v", left)
	}
}

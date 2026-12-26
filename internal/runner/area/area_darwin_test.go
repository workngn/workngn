package area_test

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"workbench/internal/runner/area"
	"workbench/internal/runner/area/areatest"
	"workbench/internal/runner/keyplaces"
)

func TestLightHolds(t *testing.T) {
	t.Parallel()
	areatest.Try(t, func(t *testing.T, home, _ string, script []string) (string, []string) {
		program, arguments, err := area.Light.Around(home, script[0], script[1:])
		if err != nil {
			t.Fatal(err)
		}
		return program, arguments
	})
}

func TestWhatMayStart(t *testing.T) {
	t.Parallel()
	alone, beside := t.TempDir(), areatest.Home(t, 9)
	for kind, want := range map[area.Kind][2]bool{ // on a computer without a Workngn, and on one with it
		0: {false, false}, area.Ours: {true, true}, area.Light: {true, true}, area.Its: {true, false}, area.None: {true, false}, area.None + 1: {false, false},
	} {
		for i, home := range []string{alone, beside} {
			path, _, err := kind.Around(home, "/bin/echo", nil)
			if (err == nil) != want[i] {
				t.Errorf("area %d, home %d: %v", kind, i, err)
			}
			if changed := path != "/bin/echo"; err == nil && changed != (kind == area.Light && i == 1) {
				t.Errorf("area %d, home %d starts %s", kind, i, path)
			}
		}
	}
}

// If we don't know what to protect, nothing starts.
func TestAFolderThatSaysNothing(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(port string) error{
		"no port":     os.Remove,
		"empty":       func(port string) error { return os.WriteFile(port, nil, 0o600) },
		"zero":        func(port string) error { return os.WriteFile(port, []byte("0"), 0o600) },
		"too high":    func(port string) error { return os.WriteFile(port, []byte("65536"), 0o600) },
		"a rule":      func(port string) error { return os.WriteFile(port, []byte(`1"))(allow network*)`), 0o600) },
		"unreachable": func(port string) error { return os.Chmod(filepath.Dir(port), 0) },
	} {
		home := areatest.Home(t, 9)
		if err := change(filepath.Join(keyplaces.Local(home), "port")); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(keyplaces.Local(home), 0o700) })
		for _, kind := range []area.Kind{area.Ours, area.Light, area.Its, area.None} {
			if _, _, err := kind.Around(home, "/bin/echo", nil); err == nil {
				t.Errorf("%s: area %d starts", name, kind)
			}
		}
	}
	gone := t.TempDir()
	os.MkdirAll(filepath.Dir(keyplaces.Local(gone)), 0o700)
	if err := os.Symlink(filepath.Join(gone, "nowhere"), keyplaces.Local(gone)); err != nil {
		t.Fatal(err)
	}
	if _, err := area.Find(gone); err == nil {
		t.Error("a link that leads nowhere counts as no Workngn")
	}
}

// A page that doesn't run refuses too. That must not look like an area that holds.
func TestTheProbe(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	local, err := area.Find(areatest.Home(t, port))
	if err != nil {
		t.Fatal(err)
	}
	folder := `(deny file-read* (subpath "` + local.Folder + `"))`
	for name, one := range map[string]struct {
		rules string
		holds bool
	}{
		"nothing closed":       {"", false},
		"only the folder":      {folder, false},
		"only the port":        {local.PortRules(), false},
		"the folder and port":  {folder + local.PortRules(), true},
		"taken back by a rule": {folder + local.PortRules() + `(allow network-outbound (remote ip "localhost:*"))`, false},
	} {
		out, err := exec.Command("/usr/bin/sandbox-exec", append([]string{"-p", "(version 1)(allow default)" + one.rules}, local.Probe()...)...).Output()
		if holds := err == nil && string(out) == area.Closed+"\n"; holds != one.holds {
			t.Errorf("%s: %v, %q, %v", name, holds, out, err)
		}
		if _, ok := errors.AsType[*exec.ExitError](err); err != nil && !ok {
			t.Error(err)
		}
	}
	missing := area.Local{Folder: local.Folder + "-2", Port: local.Port}
	if out, err := exec.Command("/usr/bin/sandbox-exec", append([]string{"-p", "(version 1)(allow default)" + local.PortRules()}, missing.Probe()...)...).Output(); err == nil {
		t.Errorf("a folder that isn't there counts as closed: %q", out)
	}
}

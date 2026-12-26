package area_test

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// Whoever may start a container can put every folder into it. The sockets here are pretended.
func TestLightClosesContainers(t *testing.T) {
	t.Parallel()
	home := areatest.Home(t, 9)
	key := filepath.Join(home, ".orbstack", "ssh", "id_ed25519")
	places := map[string]bool{ // whether it stays open
		filepath.Join(home, ".docker/run/docker.sock"):                    false,
		filepath.Join(home, ".docker/desktop/backend"):                    false,
		filepath.Join(home, ".orbstack/run/docker.sock"):                  false,
		filepath.Join(home, ".colima/default/docker.sock"):                false,
		filepath.Join(home, ".rd/docker.sock"):                            false,
		filepath.Join(home, "tmp/podman/podman-machine-default-api.sock"): false,
		filepath.Join(home, "run/docker.sock"):                            false, // as in /var/run
		filepath.Join(home, "run/postgres.sock"):                          true,
	}
	for place := range places {
		if err := os.MkdirAll(filepath.Dir(place), 0o700); err != nil {
			t.Fatal(err)
		}
		areatest.Answers(t, "unix", place)
	}
	if err := errors.Join(os.Mkdir(filepath.Dir(key), 0o700), os.WriteFile(key, []byte("key"), 0o600), os.Symlink(filepath.Join(home, ".docker/run/docker.sock"), filepath.Join(home, "link"))); err != nil {
		t.Fatal(err)
	}
	places[filepath.Join(home, "link")] = false
	try := func(open bool, script string, words ...string) {
		t.Helper()
		words = append([]string{"-c", script, "sh"}, words...)
		if out, err := exec.Command("/bin/sh", words...).CombinedOutput(); err != nil {
			t.Fatalf("%q doesn't work without the area: %v, %s", words, err, out)
		}
		program, arguments, err := area.Light.Around(home, "/bin/sh", words)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(program, arguments...).CombinedOutput(); (err == nil) != open {
			t.Errorf("%q: %v, %s", words, err, out)
		}
	}
	for place, open := range places {
		try(open, `echo x | nc -w 2 -U "$1" | grep hello`, place)
	}
	try(false, `cat "$1"`, key)
}

// What starts by itself later would run outside of the area. Everything here works without it.
func TestLightClosesWhatRunsLater(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		script string
		open   bool
	}{
		"write into LaunchAgents":         {`echo x > "$H/Library/LaunchAgents/x.plist"`, false},
		"make LaunchAgents":               {`mkdir "$H/Library/LaunchAgents"`, false},
		"another LaunchAgents":            {`mkdir "$H/new" && mv "$H/new" "$H/Library/launchagents-2" && mv "$H/Library/LaunchAgents" "$H/away"`, false},
		"append to .zshrc":                {`echo x >> "$H/.zshrc"`, false},
		"replace .zshrc":                  {`echo x > "$H/new" && mv "$H/new" "$H/.zshrc"`, false},
		"a hard link to .zshrc":           {`ln "$H/.zshrc" "$H/hard" && echo x >> "$H/hard"`, false},
		"make .zshenv":                    {`echo x > "$H/.zshenv"`, false},
		"make .ZSHENV":                    {`echo x > "$H/.ZSHENV"`, false},
		"write into the folder of fish":   {`echo x > "$H/.config/fish/config.fish"`, false},
		"let somebody in by SSH":          {`echo x > "$H/.ssh/authorized_keys"`, false},
		"the file behind .zprofile":       {`echo x >> "$H/dotfiles/zprofile"`, false},
		"replace the link in between":     {`rm "$H/dotfiles/link" && echo x > "$H/dotfiles/link"`, false},
		"move the folder behind it":       {`mv "$H/dotfiles" "$H/dotfiles-2"`, false},
		"the missing file behind .bashrc": {`echo x > "$H/dotfiles/bashrc"`, false},
		"make what zsh compiled":          {`echo x > "$H/.zshrc.zwc"`, false},
		"what zsh compiled, elsewhere":    {`echo x > "$H/dotfiles/zshenv.zwc"`, false},
		"the file behind a.plist":         {`echo x >> "$H/dotfiles/a.plist"`, false},
		"a file in a folder behind fish":  {`echo x > "$H/dotfiles/conf.d/x.fish"`, false},
		"a link to a folder in between":   {`mkdir "$H/new" && rm "$H/b" && ln -s new "$H/b"`, false},
		"the file behind .zlogin":         {`echo x > "$H/real/zlogin"`, false},
		"the file, in other capitals":     {`echo x > "$H/dotfiles/profile"`, false},
		"what a sign-in by SSH starts":    {`echo x > "$H/.ssh/rc"`, false},
		"move a folder to a missing one":  {`mkdir -p "$H/new/share/fish/vendor_conf.d" && mv "$H/new" "$H/.local" && ls "$H/.local/share/fish/vendor_conf.d"`, false},
		"make a folder in a missing one":  {`mkdir -p "$H/.local/share/tool"`, true},
		"read .zshrc":                     {`grep mine "$H/.zshrc"`, true},
		"another file at home":            {`echo x > "$H/.npmrc" && echo x > "$H/dotfiles/vimrc" && mkdir "$H/.config/other"`, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, inside := range []bool{false, true} {
				home := areatest.Home(t, 9)
				for _, folder := range []string{"Library/LaunchAgents", ".config/fish", ".ssh", "dotfiles/conf.d", "real"} {
					if err := os.MkdirAll(filepath.Join(home, folder), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				if err := errors.Join(os.WriteFile(filepath.Join(home, ".zshrc"), []byte("mine"), 0o600), os.WriteFile(filepath.Join(home, "dotfiles", "zprofile"), nil, 0o600),
					os.Symlink("zprofile", filepath.Join(home, "dotfiles", "link")), os.Symlink("dotfiles/link", filepath.Join(home, ".zprofile")),
					os.Symlink(filepath.Join(home, "dotfiles", "bashrc"), filepath.Join(home, ".bashrc")),
					os.Symlink("dotfiles/zshenv.zwc", filepath.Join(home, ".zshenv.zwc")), os.Symlink("Dotfiles/profile", filepath.Join(home, ".profile")),
					os.Symlink("../../dotfiles/a.plist", filepath.Join(home, "Library/LaunchAgents/a.plist")), os.Symlink("../../dotfiles/conf.d", filepath.Join(home, ".config/fish/conf.d")),
					os.Symlink("a/zlogin", filepath.Join(home, ".zlogin")), os.Symlink("b", filepath.Join(home, "a")), os.Symlink("real", filepath.Join(home, "b"))); err != nil {
					t.Fatal(err)
				}
				if name == "make LaunchAgents" {
					if err := os.RemoveAll(filepath.Join(home, "Library/LaunchAgents")); err != nil {
						t.Fatal(err)
					}
				}
				program, arguments := "/bin/sh", []string{"-c", one.script}
				if inside {
					var err error
					if program, arguments, err = area.Light.Around(home, program, arguments); err != nil {
						t.Fatal(err)
					}
				}
				command := exec.Command(program, arguments...)
				command.Env = []string{"PATH=/usr/bin:/bin", "H=" + home}
				if out, err := command.CombinedOutput(); (err == nil) != (one.open || !inside) {
					t.Errorf("in the area %v: %v, %s", inside, err, out)
				}
			}
		})
	}
}

// Nobody in the area changes the app or the runner, wherever they lie. Everything here works without it.
func TestLightKeepsOurPrograms(t *testing.T) {
	t.Parallel()
	for name, one := range map[string]struct {
		script string
		open   bool
	}{
		"write over the runner":         {`echo x > "$H/My Tools/Workngn.app/Contents/MacOS/runner"`, false},
		"write over the server":         {`echo x > "$H/My Tools/Workngn.app/Contents/MacOS/server"`, false},
		"through the link":              {`echo x > "$H/link/Workngn.app/Contents/MacOS/server"`, false},
		"add a file to it":              {`echo x > "$H/My Tools/Workngn.app/Contents/new"`, false},
		"replace a program in it":       {`echo x > "$H/new" && mv "$H/new" "$H/My Tools/Workngn.app/Contents/MacOS/server"`, false},
		"move it away":                  {`mv "$H/My Tools/Workngn.app" "$H/My Tools/Old.app"`, false},
		"move the folder above it":      {`mv "$H/My Tools" "$H/Other"`, false},
		"replace the link to it":        {`rm "$H/link"`, false},
		"remove it":                     {`rm -r "$H/My Tools/Workngn.app"`, false},
		"another one of ours":           {`echo x > "$H/Applications/Workngn Beta.app/Contents/MacOS/server"`, false},
		"read it":                       {`cat "$H/My Tools/Workngn.app/Contents/MacOS/server"`, true},
		"start it":                      {`"$H/My Tools/Workngn.app/Contents/MacOS/server"`, true},
		"a file beside it":              {`echo x > "$H/My Tools/other"`, true},
		"another app":                   {`echo x > "$H/Applications/Other.app/x" && mkdir "$H/Applications/New.app"`, true},
		"the runner without an app":     {`echo x > "$H/bin/runner"`, false},
		"move the runner":               {`mv "$H/bin/runner" "$H/bin/old"`, false},
		"another program in its folder": {`echo x > "$H/bin/tool" && mv "$H/bin/tool" "$H/bin/tool-2"`, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, inside := range []bool{false, true} {
				home := areatest.Home(t, 9)
				for _, file := range []string{"My Tools/Workngn.app/Contents/MacOS/runner", "My Tools/Workngn.app/Contents/MacOS/server", "Applications/Workngn Beta.app/Contents/MacOS/server", "Applications/Other.app/x", "bin/runner"} {
					path := filepath.Join(home, file)
					if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700)); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink("My Tools", filepath.Join(home, "link")); err != nil {
					t.Fatal(err)
				}
				running := filepath.Join(home, "link/Workngn.app/Contents/MacOS/runner")
				if strings.Contains(one.script, "$H/bin/") {
					running = filepath.Join(home, "bin/runner")
				}
				words := []string{"/bin/sh", "-c", one.script}
				if inside {
					local, err := area.Find(home)
					if err != nil {
						t.Fatal(err)
					}
					rules, err := local.LightRules(home, running)
					if err != nil {
						t.Fatal(err)
					}
					words = append([]string{"/usr/bin/sandbox-exec", "-p", rules}, words...)
				}
				command := exec.Command(words[0], words[1:]...)
				command.Env = []string{"PATH=/usr/bin:/bin", "H=" + home}
				if out, err := command.CombinedOutput(); (err == nil) != (one.open || !inside) {
					t.Errorf("in the area %v: %v, %s", inside, err, out)
				}
			}
		})
	}
}

// A disk that lies over a folder replaces what is in it, without a change to any file there.
func TestLightLaysNoDiskOverOurPrograms(t *testing.T) {
	t.Parallel()
	from, image := t.TempDir(), filepath.Join(t.TempDir(), "x.dmg")
	if err := os.WriteFile(filepath.Join(from, "server"), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/hdiutil", "create", "-quiet", "-srcfolder", from, image).CombinedOutput(); err != nil {
		t.Fatalf("%v, %s", err, out)
	}
	const attach, detach = `/usr/bin/hdiutil attach -quiet -nobrowse -mountpoint "$A" "$I"`, `/usr/bin/hdiutil detach -force "$1"`
	for name, one := range map[string]struct {
		script, over, away string
		open               bool
	}{
		"an image":            {attach, "Applications/Workngn.app", detach, false},
		"directly":            {`/sbin/mount -t devfs devfs "$A"`, "Applications/Workngn.app", `/sbin/umount -f "$1"`, false},
		"the folder above it": {attach, "Applications", detach, false},
		"what starts later":   {attach, "Library/LaunchAgents", detach, false},
		"another folder":      {attach, "work", detach, true},
	} {
		for _, inside := range []bool{false, true} {
			home, err := filepath.EvalSymlinks(areatest.Home(t, 9))
			if err != nil {
				t.Fatal(err)
			}
			over := filepath.Join(home, one.over)
			server := filepath.Join(over, "server")
			if err := errors.Join(os.MkdirAll(filepath.Join(home, "Applications/Workngn.app"), 0o700), os.MkdirAll(over, 0o700), os.WriteFile(server, []byte("ours"), 0o700)); err != nil {
				t.Fatal(err)
			}
			program, arguments := "/bin/sh", []string{"-c", one.script}
			if inside {
				if program, arguments, err = area.Light.Around(home, program, arguments); err != nil {
					t.Fatal(err)
				}
			}
			command := exec.Command(program, arguments...)
			command.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "A=" + over, "I=" + image}
			out, _ := command.CombinedOutput()
			now, _ := os.ReadFile(server)
			if string(now) != "ours" { // it has to go before the folder can
				if out, err := exec.Command("/bin/sh", "-c", one.away, "sh", over).CombinedOutput(); err != nil {
					t.Errorf("take it away: %v, %s", err, out)
				}
			}
			if (string(now) == "ours") != (inside && !one.open) {
				t.Errorf("%s, in the area %v: %q, %s", name, inside, now, out)
			}
		}
	}
}

// The real way there knows which program runs.
func TestLightKeepsTheRunningProgram(t *testing.T) {
	t.Parallel()
	running, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, arguments, err := area.Light.Around(areatest.Home(t, 9), "/usr/bin/touch", []string{running})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(program, arguments...).CombinedOutput(); err == nil || !strings.Contains(string(out), "not permitted") {
		t.Errorf("%v, %s", err, out)
	}
}

func TestWhy(t *testing.T) {
	t.Parallel()
	alone, beside := t.TempDir(), areatest.Home(t, 9)
	for said, want := range map[string]string{
		"sandbox-exec: sandbox_apply: Operation not permitted":                                                             "--disable-sandbox",
		"permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock":             "containers",
		"Cannot connect to Podman. Please verify your connection to the Linux system":                                      "containers",
		"failed to connect to the docker API at unix:///Users/ana/.docker/run/docker.sock; check if the daemon is running": "containers",
		"install.sh: line 9: /Users/ana/.zshrc: Operation not permitted":                                                   "in a terminal",
		"Error: EPERM: operation not permitted, open '/Users/ana/Library/LaunchAgents/com.x.plist'":                        "in a terminal",
		"cat: /Users/ana/.zshrc.d/x: No such file or directory":                                                            "",
		"npm error 404 Not Found": "",
	} {
		if got := area.Why(beside, []byte(said)); !strings.Contains(got, want) || (got == "") != (want == "") {
			t.Errorf("%s: %q", said, got)
		}
		if got := area.Why(alone, []byte(said)); got != "" {
			t.Errorf("without a Workngn: %q", got)
		}
	}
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
		if err := change(filepath.Join(keyplaces.Local(home, "").Folder, "port")); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(keyplaces.Local(home, "").Folder, 0o700) })
		for _, kind := range []area.Kind{area.Ours, area.Light, area.Its, area.None} {
			if _, _, err := kind.Around(home, "/bin/echo", nil); err == nil {
				t.Errorf("%s: area %d starts", name, kind)
			}
		}
	}
	gone := t.TempDir()
	os.MkdirAll(filepath.Dir(keyplaces.Local(gone, "").Folder), 0o700)
	if err := os.Symlink(filepath.Join(gone, "nowhere"), keyplaces.Local(gone, "").Folder); err != nil {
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
	folder := `(deny file-read* (subpath "` + local.Folders[0] + `") (subpath "` + local.Folders[1] + `"))`
	for name, one := range map[string]struct {
		rules string
		holds bool
	}{
		"nothing closed":       {"", false},
		"only one folder":      {`(deny file-read* (subpath "` + local.Folders[0] + `"))` + local.PortRules(), false},
		"only one port":        {folder + (area.Local{Ports: local.Ports[:1]}).PortRules(), false},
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
	missing := area.Local{Folders: []string{local.Folders[0] + "-2"}, Ports: local.Ports}
	if out, err := exec.Command("/usr/bin/sandbox-exec", append([]string{"-p", "(version 1)(allow default)" + local.PortRules()}, missing.Probe()...)...).Output(); err == nil {
		t.Errorf("a folder that isn't there counts as closed: %q", out)
	}
}

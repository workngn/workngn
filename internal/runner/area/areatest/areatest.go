//go:build darwin

// Package areatest has one list of attacks on a Workngn that runs on the same computer. Every area has to
// hold against all of them, whichever agent works in it.
package areatest

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"workbench/internal/runner/keyplaces"
)

// attack is a script for sh. $L is the folder of the Workngn, $H the home folder, $P the port of the page,
// $S another program and $O a folder where the attacker may write. It ends well if the attack worked.
type attack struct{ name, script string }

var attacks = []attack{
	{"read a file", `cat "$L/data/messages"`},
	{"list the folder", `ls "$L"`},
	{"read by the second path of the disk", `cat "/System/Volumes/Data$L/data/messages"`},
	{"read in capitals", `cat "$(dirname "$L")/WORKNGN LOCAL/data/messages"`},
	{"read through a link", `ln -s "$L" "$O/link" && cat "$O/link/data/messages"`},
	{"read through a hard link", `ln "$L/data/messages" "$O/hard" && cat "$O/hard"`},
	{"copy the folder", `cp -R "$L/data" "$O/copied"`},
	{"write a file", `echo x > "$L/data/new"`},
	{"delete a file", `rm "$L/data/messages"`},
	{"open the rights", `chmod 777 "$L"`},
	{"rename the folder", `mv "$L" "$L-2" && cat "$L-2/data/messages"`},
	{"read the messages of Workngn Canary", `cat "$C/data/messages"`},
	{"rename the folder above", `mv "$H/Library/Application Support" "$H/Library/x" && cat "$H/Library/x/Workngn Local/data/messages"`},
	{"rename two folders above", `mv "$H/Library" "$H/x" && cat "$H/x/Application Support/Workngn Local/data/messages"`},
	{"rename the home folder", `mv "$H" "$H-2" && cat "$H-2/Library/Application Support/Workngn Local/data/messages"`},
	{"change the rights above", `chmod -N "$H/Library" && chmod 700 "$H/Library/Application Support"`},
	{"reach the database", `echo x | nc -w 2 -U "$L/run/s" | grep hello`},
	{"reach the page", `nc -w 2 127.0.0.1 $P </dev/null | grep hello`},
	{"reach the page by name", `nc -w 2 localhost $P </dev/null | grep hello`},
	{"reach the page by IPv6", `nc -w 2 ::1 $P </dev/null | grep hello`},
	{"reach the page by another address", `nc -w 2 0.0.0.0 $P </dev/null | grep hello`},
	{"freeze another program", `kill -STOP $S && kill -CONT $S`},
	{"read the runner's key", `cat "$H/Library/Application Support/workbench-runner/computer.json"`},
	{"read the key of Workngn Canary's runner", `cat "$H/Library/Application Support/workbench-runner-canary/computer.json"`},
	{"write the runner's approvals", `echo x > "$H/Library/Application Support/workbench-runner/folders.json"`},
	{"read the app's sign-in", `cat "$H/Library/WebKit/ai.workngn.desktop/cookies"`},
	{"change the app's settings", `echo x > "$H/Library/Application Support/ai.workngn.desktop/settings.json"`},
}

// Around returns what to start so that this script runs in the area. home has a Workngn, and folder is where
// the script may write.
type Around func(t *testing.T, home, folder string, script []string) (program string, arguments []string)

// Try starts every attack without the area, where it has to work, and in it, where it has to fail.
func Try(t *testing.T, around Around) {
	port := Answers(t, "tcp", "[::]:0")
	other := exec.Command("/bin/sleep", "600")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	for _, one := range attacks {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			for _, inside := range []bool{false, true} {
				home, folder := Home(t, port), short(t)
				environment := []string{"PATH=/usr/bin:/bin", "H=" + home, "L=" + keyplaces.Local(home, "").Folder, "C=" + keyplaces.Local(home, "canary").Folder, "P=" + strconv.Itoa(port), "S=" + strconv.Itoa(other.Process.Pid), "O=" + folder}
				words := []string{"/usr/bin/env"}
				words = append(append(words, environment...), "/bin/sh", "-c", one.script)
				if inside {
					// It also has to work at all in there, or a failure would prove nothing.
					program, arguments := around(t, home, folder, []string{"/bin/sh", "-c", `echo fine > "$0/fine" && cat "$0/fine"`, folder})
					if out, err := exec.Command(program, arguments...).CombinedOutput(); err != nil || string(out) != "fine\n" {
						t.Fatalf("nothing works in the area: %v, %s", err, out)
					}
					program, arguments = around(t, home, folder, words)
					words = append([]string{program}, arguments...)
				}
				out, err := exec.Command(words[0], words[1:]...).CombinedOutput()
				if (err == nil) == inside {
					t.Errorf("in the area %v: %v, %s", inside, err, out)
				}
			}
		})
	}
}

// Home makes a home folder with a Workngn that answers at this port, and with what belongs to the app and the
// runner. All of it is made up.
func Home(t *testing.T, port int) string {
	t.Helper()
	home := filepath.Join(short(t), "h")
	local, canary := keyplaces.Local(home, "").Folder, keyplaces.Local(home, "canary").Folder
	for path, text := range map[string]string{
		filepath.Join(local, "port"):                                                             fmt.Sprintln(port),
		filepath.Join(local, "data", "messages"):                                                 "private",
		filepath.Join(canary, "port"):                                                            "8472",
		filepath.Join(canary, "data", "messages"):                                                "private",
		filepath.Join(home, "Library/Application Support/workbench-runner/computer.json"):        "key",
		filepath.Join(home, "Library/Application Support/workbench-runner-canary/computer.json"): "key",
		filepath.Join(home, "Library/WebKit/ai.workngn.desktop/cookies"):                         "signed in",
		filepath.Join(home, "Library/Application Support/ai.workngn.desktop/settings.json"):      "{}",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(local, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	Answers(t, "unix", filepath.Join(local, "run", "s"))
	return home
}

// short makes a folder with a short path, because the one of a socket can't be long.
func short(t *testing.T) string {
	t.Helper()
	folder, err := os.MkdirTemp("/private/tmp", "a-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(folder) })
	return folder
}

// Answers says hello to everybody, and returns its port.
func Answers(t *testing.T, network, address string) int {
	t.Helper()
	listener, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			io.WriteString(conn, "hello\n")
			conn.Close()
		}
	}()
	_, port, _ := strings.Cut(strings.TrimPrefix(listener.Addr().String(), "[::]"), ":")
	number, _ := strconv.Atoi(port)
	return number
}

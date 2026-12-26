package process

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/testenv"
)

// A program can get away from us, if it leaves its parent, group and session at once and has nothing
// open in the run's folders. The system's sandbox must still hold it, as every child inherits it. This
// tries the system's own sandbox, with rules like those that we ask Claude Code for. Whether Claude
// Code's rules are as strict, only the first real runs can show.
//
// It starts the program without our helper, which could find and end it before it tries anything.
func TestSandboxHoldsWhoGetsAway(t *testing.T) {
	testenv.Need(t, "/usr/bin/perl")
	t.Parallel()
	// It says that it's alone, tries, and then writes what happened into the copy, which it may do.
	const away = `exit if fork; POSIX::setsid(); exit if fork; chdir "/";
		alarm 15; while (getppid() != 1) { select undef, undef, undef, 0.01 }
		$p = getppid(); $s = POSIX::getpgrp() == $ENV{GROUP} ? "same group" : "alone";
		$a = open(F, ">", $ENV{OUT}) ? "wrote" : "no write"; close F;
		$b = open(G, "<", $ENV{SECRET}) ? "read" : "no read"; close G;
		open(H, ">", "$ENV{OWN}.new"); print H "$p, $s, $a, $b"; close H; rename "$ENV{OWN}.new", $ENV{OWN}`
	for _, sandbox := range []bool{false, true} {
		folder, closed := realName(t.TempDir()), realName(t.TempDir())
		out, secret, own := filepath.Join(closed, "out"), filepath.Join(closed, "secret"), filepath.Join(folder, "own")
		if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		arguments := []string{"/usr/bin/perl", "-MPOSIX", "-e", away}
		// Without the sandbox, both have to work, or the test would prove nothing.
		want := "1, alone, wrote, read"
		if sandbox {
			rules := fmt.Sprintf(`(version 1)(allow default)(deny file-write*)(allow file-write* (subpath %q) (literal "/dev/null"))(deny file-read* (subpath %q))`, folder, closed)
			arguments = append([]string{"/usr/bin/sandbox-exec", "-p", rules}, arguments...)
			want = "1, alone, no write, no read"
		}
		cmd := exec.Command(arguments[0], arguments[1:]...)
		cmd.Env = []string{"OUT=" + out, "SECRET=" + secret, "OWN=" + own, fmt.Sprintf("GROUP=%d", syscall.Getpgrp())}
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		var got []byte
		for deadline := time.Now().Add(20 * time.Second); len(got) == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			got, _ = os.ReadFile(own)
		}
		if len(got) == 0 {
			t.Fatal("no result from the reparented Perl process")
		}
		if string(got) != want {
			t.Errorf("sandbox %v: %q, want %q", sandbox, got, want)
		}
		if _, err := os.Stat(out); (err == nil) == sandbox {
			t.Errorf("sandbox %v: the file outside: %v", sandbox, err)
		}
	}
}

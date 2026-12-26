//go:build !windows

package journal

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"workbench/internal/runner/testenv"
)

const (
	helperFolder = "JOURNAL_TEST_FOLDER"
	helperHalf   = "JOURNAL_TEST_HALF" // after how many events it dies in the middle of a line
)

func TestMain(m *testing.M) {
	if folder := os.Getenv(helperFolder); folder != "" {
		time.AfterFunc(time.Minute, func() { os.Exit(3) }) // never stay behind
		fmt.Println(helper(folder))
		os.Exit(1)
	}
	flag.Parse()
	if tests := flag.Lookup("test.parallel"); tests.Value.(flag.Getter).Get().(int) > 4 {
		tests.Value.Set("4")
	}
	os.Exit(testenv.Run(m))
}

// eventFor makes the event that belongs to a number, so a wrong number can be seen.
func eventFor(number int64) string {
	return fmt.Sprintf(`{"n":%d,"text":"%s"}`, number, strings.Repeat("x", int(number*7919%60_000)))
}

// helper writes, sends and confirms until someone kills it. It names each number that it was promised.
func helper(folder string) error {
	j, err := Open(folder, run)
	if err != nil {
		return err
	}
	fmt.Println("open", j.State().Last)
	if left, err := strconv.Atoi(os.Getenv(helperHalf)); err == nil {
		write := j.write
		j.write = func(data []byte, at int64) (int, error) {
			if left--; left < 0 {
				write(data[:1+rand.IntN(len(data)-1)], at)
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
				time.Sleep(time.Minute)
			}
			return write(data, at)
		}
	}
	for {
		want := j.State().Last + 1
		number, err := j.Append([]byte(eventFor(want)))
		if errors.Is(err, ErrFull) {
			fmt.Println("full")
			time.Sleep(time.Minute)
		}
		if err != nil || number != want {
			return fmt.Errorf("append: %d instead of %d, %w", number, want, err)
		}
		fmt.Println("wrote", number)
		if number%5 == 0 {
			if err := j.Confirmed(number); err != nil {
				return err
			}
			fmt.Println("confirmed", number)
		}
	}
}

func start(t *testing.T, folder string, more ...string) (*exec.Cmd, *bufio.Scanner) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0])
	cmd.Env = append(append(os.Environ(), helperFolder+"="+folder), more...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, bufio.NewScanner(out)
}

func TestKilledWhileItWrites(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	path := filepath.Join(folder, run+".log")
	broken, wrote, confirmed := 0, int64(0), int64(0)
	for round := range 40 {
		var more []string
		if round%2 == 1 { // the system rarely stops a write halfway by itself
			more = []string{fmt.Sprint(helperHalf, "=", rand.IntN(4))}
		}
		cmd, lines := start(t, folder, more...)
		if !lines.Scan() || !strings.HasPrefix(lines.Text(), "open ") {
			t.Fatalf("round %d: %s", round, lines.Text())
		}
		wrote, _ = strconv.ParseInt(lines.Text()[len("open "):], 10, 64)
		if more == nil {
			time.AfterFunc(time.Duration(rand.IntN(8000))*time.Microsecond, func() { cmd.Process.Kill() })
		}
		for lines.Scan() {
			what, text, _ := strings.Cut(lines.Text(), " ")
			number, err := strconv.ParseInt(text, 10, 64)
			switch {
			case what == "full":
			case err != nil:
				t.Fatalf("round %d: %s", round, lines.Text())
			case what == "wrote":
				wrote = number
			case what == "confirmed":
				confirmed = number
			}
		}
		cmd.Wait()
		if data, _ := os.ReadFile(path); len(data) > 0 && data[len(data)-1] != '\n' {
			broken++
		}
		j := open(t, folder)
		s := j.State()
		if s.Last < wrote || s.Last > wrote+1 && !s.Full || s.Confirmed < confirmed || s.Confirmed > s.Last {
			t.Fatalf("round %d: wrote %d, confirmed %d, but now %+v", round, wrote, confirmed, s)
		}
		for i, event := range list(t, j) {
			if event != eventFor(int64(i+1)) && !(s.Full && i+1 == int(s.Last)) {
				t.Fatalf("round %d: event %d is %.60s", round, i+1, event)
			}
		}
		close(t, j)
		if s.Full {
			if err := Remove(folder, run); err != nil {
				t.Fatal(err)
			}
			wrote, confirmed = 0, 0
		}
	}
	if broken < 15 {
		t.Errorf("only %d of 40 kills left half a line", broken)
	}
}

func TestAnotherProgramHasTheRun(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	cmd, lines := start(t, folder)
	if !lines.Scan() || !strings.HasPrefix(lines.Text(), "open ") {
		t.Fatal(lines.Text())
	}
	if _, err := Open(folder, run); !errors.Is(err, ErrBusy) {
		t.Errorf("open: %v", err)
	}
	if err := Remove(folder, run); !errors.Is(err, ErrBusy) {
		t.Errorf("remove: %v", err)
	}
	cmd.Process.Kill()
	for lines.Scan() {
	}
	cmd.Wait()
	list(t, open(t, folder)) // the lock ended with the program
}

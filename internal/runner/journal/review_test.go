//go:build !windows

package journal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The end of the log was damaged after its last events were sent.
func TestResumeSkipsWhatTheServerHas(t *testing.T) {
	t.Parallel()
	for what, cut := range map[string]func(data []byte) []byte{
		"the last end of a line": func(data []byte) []byte { return append(data[:len(data)-1:len(data)-1], 'x') },
		"two whole lines":        func(data []byte) []byte { return bytes.Join(bytes.SplitAfter(data, []byte("\n"))[:3], nil) },
		"everything":             func([]byte) []byte { return nil },
	} {
		for _, before := range []int{0, 1, 3} { // events from after the restart, before the connection
			t.Run(fmt.Sprint(what, ", ", before, " new ones"), func(t *testing.T) {
				t.Parallel()
				folder := t.TempDir()
				j := open(t, folder)
				for i := range 5 {
					add(t, j, fmt.Sprintf(`{"old":%d}`, i+1), int64(i+1))
				}
				next(t, j, 0, all)
				close(t, j)
				path := filepath.Join(folder, run+".log")
				data, _ := os.ReadFile(path)
				if err := os.WriteFile(path, cut(data), 0o600); err != nil {
					t.Fatal(err)
				}
				j = open(t, folder)
				for i := range before {
					if _, err := j.Append(fmt.Appendf(nil, `{"new":%d}`, i+1)); err != nil {
						t.Fatal(err)
					}
				}
				if err := j.Resume(5); err != nil {
					t.Fatal(err)
				}
				if s := j.State(); s.Last != int64(5+before) || s.Confirmed != 5 {
					t.Fatalf("state: %+v", s)
				}
				for i := before; i < 4; i++ {
					add(t, j, fmt.Sprintf(`{"new":%d}`, i+1), int64(6+i))
				}
				for range 2 {
					got := list(t, j)
					for i, event := range got[:5] {
						if event != fmt.Sprintf(`{"old":%d}`, i+1) && !isNote(event) {
							t.Errorf("event %d: %s", i+1, event)
						}
					}
					same(t, "new events", got[5:], []string{`{"new":1}`, `{"new":2}`, `{"new":3}`, `{"new":4}`})
					close(t, j)
					j = open(t, folder)
				}
			})
		}
	}
}

func TestResumeInTheMiddleOfARun(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	for i := range 6 {
		add(t, j, fmt.Sprintf(`{"n":%d}`, i+1), int64(i+1))
	}
	next(t, j, 0, Limits{4, 1000})
	want := list(t, j)
	for _, number := range []int64{4, 2, 0} { // the last answers may have been lost
		if err := j.Resume(number); err != nil {
			t.Fatal(err)
		}
		if s := j.State(); s.Last != 6 || s.Confirmed != 4 {
			t.Errorf("state: %+v", s)
		}
	}
	same(t, "events", list(t, j), want)
	for _, bad := range []int64{-1, mostNumbers + 1, 1 << 62} {
		if err := j.Resume(bad); !errors.Is(err, ErrNumber) {
			t.Errorf("resume at %d: %v", bad, err)
		}
	}
	if err := j.Confirmed(7); !errors.Is(err, ErrNumber) {
		t.Errorf("confirmed: %v", err)
	}
	close(t, j)
	if err := j.Resume(1); !errors.Is(err, ErrClosed) {
		t.Errorf("closed: %v", err)
	}
}

func TestResumeOnAFullDisk(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	add(t, j, `{"n":1}`, 1)
	add(t, j, `{"n":2}`, 2)
	works := j.fails(5, syscall.ENOSPC)
	if err := j.Resume(5); !errors.Is(err, ErrDiskFull) {
		t.Errorf("resume: %v", err)
	}
	works()
	add(t, j, `{"n":3}`, 7)
	if got := list(t, j); !strings.Contains(got[5], "2 events") || j.State().Missing != 2 {
		t.Errorf("events: %q, %+v", got, j.State())
	}
}

func TestResumeKeepsAFullLogFull(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	event := `{"text":"` + strings.Repeat("x", 900_000) + `"}`
	var err error
	for err == nil {
		_, err = j.Append([]byte(event))
	}
	if err := j.Resume(3); err != nil {
		t.Fatal(err)
	}
	if s := j.State(); !s.Full || s.Last != 15 {
		t.Errorf("state: %+v", s)
	}
	close(t, j)
	if s := open(t, folder).State(); !s.Full || s.Last != 15 {
		t.Errorf("state: %+v", s)
	}
}

func TestRefusedEventsAreMissingToo(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	for _, bad := range []string{"", "x", "[]", `{"text":"` + strings.Repeat("x", 2<<20) + `"}`, `{"n":1e999}`} {
		if n, err := j.Append([]byte(bad)); err == nil {
			t.Errorf("%.20q got number %d", bad, n)
		}
	}
	add(t, j, `{}`, 2)
	if got := list(t, j); !isNote(got[0]) || !strings.Contains(got[0], "5 events") || j.State().Missing != 5 {
		t.Errorf("events: %q, %+v", got, j.State())
	}
}

// Postgres takes none of these in a jsonb.
func TestCleansTextThatTheServerCantKeep(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	for i, one := range [][2]string{
		{"{\"a\":\"x\xff\xfey\"}", "{\"a\":\"x\ufffdy\"}"},
		{`{"a":"x\u0000y"}`, `{"a":"x\ufffdy"}`},
		{`{"\u0000":1}`, `{"\ufffd":1}`},
		{`{"a":"\\u0000 \\\u0000 \\"}`, `{"a":"\\u0000 \\\ufffd \\"}`},
		{`{"a":"\ud83d\ude00 \u00e9"}`, `{"a":"\ud83d\ude00 \u00e9"}`},
		{`{"a":"\ud83d"}`, `{"a":"\ufffd"}`},
		{`{"a":"\ud83dx\ude00"}`, `{"a":"\ufffdx\ufffd"}`},
		{`{"a":"\ud83d\ud83d\ude00"}`, `{"a":"\ufffd\ud83d\ude00"}`},
		{`{"a":"\ud83d\n\uD83D\u0041"}`, `{"a":"\ufffd\n\ufffd\u0041"}`},
	} {
		add(t, j, one[0], int64(i+1))
		same(t, one[0], []string{string(next(t, j, int64(i), all)[0].Event)}, []string{one[1]})
	}
}

// After a failed sync, some systems forget the lines and still say yes the next time.
func TestWritesAgainAfterAFailedSync(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	add(t, j, `{"n":1}`, 1)
	next(t, j, 0, all)
	safe := j.end
	add(t, j, `{"n":2}`, 2)
	add(t, j, `{"n":3}`, 3)
	sync, write := j.sync, j.write
	written := map[int64]int{}
	j.write = func(data []byte, at int64) (int, error) {
		written[at] += len(data)
		return write(data, at)
	}
	j.sync = func() error { return syscall.EIO }
	if _, err := j.Next(0, all); err == nil {
		t.Fatal("it gave out what isn't safe")
	}
	if len(written) != 0 {
		t.Errorf("written before the first failure: %v", written)
	}
	if _, err := j.Next(0, all); err == nil || written[safe] != int(j.end-safe) || len(written) != 1 {
		t.Errorf("written again: %v, from %d to %d", written, safe, j.end)
	}
	j.write = func([]byte, int64) (int, error) { return 0, syscall.EIO }
	j.sync = sync
	if _, err := j.Next(0, all); err == nil {
		t.Error("it didn't notice that writing again failed")
	}
	j.write = write
	same(t, "events", list(t, j), []string{`{"n":1}`, `{"n":2}`, `{"n":3}`})
}

func TestALineThatCantBeRead(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	for i := range 3 {
		add(t, j, fmt.Sprintf(`{"n":%d}`, i+1), int64(i+1))
	}
	read, bad, fails := j.readAt, j.places[1].start, 2
	j.readAt = func(data []byte, at int64) (int, error) {
		if at == bad && fails > 0 {
			fails--
			return 0, syscall.EIO
		}
		return read(data, at)
	}
	same(t, "after two tries", list(t, j), []string{`{"n":1}`, `{"n":2}`, `{"n":3}`})
	fails = 1000
	got := list(t, j)
	if got[0] != `{"n":1}` || !isNote(got[1]) || got[2] != `{"n":3}` {
		t.Errorf("events: %q", got)
	}
	if j.State().Problem == nil || fails < 990 {
		t.Errorf("problem %v after %d tries", j.State().Problem, 1000-fails)
	}
	fails = 0
	same(t, "a number doesn't change its event", list(t, j), got)
}

func TestRemovesTheLogLast(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	close(t, open(t, folder))
	if err := os.MkdirAll(filepath.Join(folder, run+".sent", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Remove(folder, run); err == nil {
		t.Error("nobody heard that something is left")
	}
	if _, err := os.Stat(filepath.Join(folder, run+".log")); err != nil {
		t.Error("the log went before the confirmed number")
	}
}

func TestANewLogIsSafeInItsFolder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	os.Chmod(folder, 0o300) // files can be made, but the folder can't be opened to make them safe
	defer os.Chmod(folder, 0o700)
	if j, err := Open(folder, run); err == nil {
		j.Close()
		t.Error("nobody heard that the new log isn't safe")
	}
}

func TestResumeOnAFullDiskWithAFullLog(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	event := `{"text":"` + strings.Repeat("x", 900_000) + `"}`
	var err error
	for err == nil {
		_, err = j.Append([]byte(event))
	}
	works := j.fails(5, syscall.ENOSPC)
	if err := j.Resume(3); !errors.Is(err, ErrDiskFull) || j.State().Full {
		t.Errorf("resume: %v, %+v", err, j.State())
	}
	works()
	add(t, j, `{}`, 5) // the lines are gone, so there is room again
}

// The runner starts again, once or twice, before it could connect. Nobody has seen the new events yet,
// but on the disk they look like the old ones.
func TestRestartsBeforeTheFirstConnection(t *testing.T) {
	t.Parallel()
	for _, restarts := range []int{1, 2} {
		for _, sent := range []string{"a good number", "no number", "a broken number"} {
			t.Run(fmt.Sprint(restarts, " restarts, ", sent), func(t *testing.T) {
				t.Parallel()
				folder := t.TempDir()
				j := open(t, folder)
				for i := range 5 {
					add(t, j, fmt.Sprintf(`{"old":%d}`, i+1), int64(i+1))
				}
				next(t, j, 0, all)
				close(t, j)
				path := filepath.Join(folder, run)
				data, _ := os.ReadFile(path + ".log")
				lines := bytes.SplitAfter(data, []byte("\n"))
				if err := os.WriteFile(path+".log", bytes.Join(lines[:2], nil), 0o600); err != nil {
					t.Fatal(err)
				}
				damage := func() {
					switch sent {
					case "no number":
						os.Remove(path + ".given")
					case "a broken number":
						os.WriteFile(path+".given", []byte("7 x\n"), 0o600)
					}
				}
				damage()
				var want []string
				j = open(t, folder)
				for i := range restarts + 1 {
					for range 5 {
						event := fmt.Sprintf(`{"new":%d}`, len(want)+1)
						if _, err := j.Append([]byte(event)); err != nil {
							t.Fatal(err)
						}
						want = append(want, event)
					}
					if i < restarts {
						close(t, j)
						damage()
						j = open(t, folder)
					}
				}
				if err := j.Resume(5); err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, event := range next(t, j, 5, all) {
					if !isNote(string(event.Event)) {
						got = append(got, string(event.Event))
					}
				}
				if note := strings.Contains(strings.Join(list(t, j), ""), "here twice"); note != (sent != "a good number") {
					t.Errorf("a note about events that may be there twice: %t", note)
				}
				if sent != "a good number" {
					got = got[max(0, len(got)-len(want)):] // before them, old ones may come once more
				}
				same(t, "events after what the server has", got, want)
			})
		}
	}
}

// Resume gives events new numbers. One that can't be read then leaves a note, and doesn't just vanish.
func TestResumeWithLinesThatCantBeRead(t *testing.T) {
	t.Parallel()
	for _, all := range []bool{false, true} {
		j := open(t, t.TempDir())
		for i := range 3 {
			add(t, j, fmt.Sprintf(`{"n":%d}`, i+1), int64(i+1))
		}
		read, bad := j.readAt, j.places[1].start
		j.readAt = func(data []byte, at int64) (int, error) {
			if all || at == bad {
				return 0, syscall.EIO
			}
			return read(data, at)
		}
		if err := j.Resume(5); err != nil {
			t.Fatal(err)
		}
		j.readAt = read
		got := list(t, j)[5:]
		if len(got) != 3 || !isNote(got[1]) || isNote(got[0]) != all || isNote(got[2]) != all {
			t.Errorf("all of them %t: %q", all, got)
		}
	}
}

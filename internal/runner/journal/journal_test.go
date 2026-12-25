//go:build !windows

package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const run = "APP-12-1"

var all = Limits{Events: 1 << 30, Bytes: 1 << 30}

func open(t *testing.T, folder string) *Journal {
	t.Helper()
	j, err := Open(folder, run)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { j.Close() })
	return j
}

// openFast doesn't wait for the disk, for tests that open a log very often.
func openFast(t *testing.T, folder string) *Journal {
	t.Helper()
	j := open(t, folder)
	j.sync = func() error { return nil }
	return j
}

func add(t *testing.T, j *Journal, event string, want int64) {
	t.Helper()
	if n, err := j.Append([]byte(event)); err != nil || n != want {
		t.Fatalf("append %.40s: number %d, %v. Want %d", event, n, err, want)
	}
}

func next(t *testing.T, j *Journal, after int64, most Limits) []Event {
	t.Helper()
	events, err := j.Next(after, most)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// list checks that the numbers follow each other, and returns the events.
func list(t *testing.T, j *Journal) (texts []string) {
	t.Helper()
	for i, event := range next(t, j, 0, all) {
		if event.Number != int64(i+1) {
			t.Fatalf("event %d has number %d", i+1, event.Number)
		}
		if !json.Valid(event.Event) {
			t.Fatalf("event %d isn't JSON: %.80q", i+1, event.Event)
		}
		texts = append(texts, string(event.Event))
	}
	if last := j.State().Last; last != int64(len(texts)) {
		t.Fatalf("%d events, but the last number is %d", len(texts), last)
	}
	return texts
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: %.300q, want %.300q", what, got, want)
	}
}

func isNote(event string) bool { return strings.HasPrefix(event, `{"kind":"note","text":"`) }

func close(t *testing.T, j *Journal) {
	t.Helper()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestNumbersEventsAndKeepsThem(t *testing.T) {
	t.Parallel()
	folder := t.TempDir() + "/settings/logs"
	j := open(t, folder)
	if events := next(t, j, 0, all); len(events) != 0 {
		t.Fatalf("an empty log has %v", events)
	}
	add(t, j, `{"kind":"said","text":"a\nb"}`, 1)
	add(t, j, "{\n  \"kind\": \"ran\"\n}", 2)
	want := []string{`{"kind":"said","text":"a\nb"}`, `{"kind":"ran"}`}
	same(t, "events", list(t, j), want)
	close(t, j)
	j = open(t, folder)
	same(t, "events after a restart", list(t, j), want)
	add(t, j, `{}`, 3)
	same(t, "events", list(t, j), append(want, `{}`))
	sent, _ := json.Marshal(next(t, j, 2, all))
	if string(sent) != `[{"number":3,"event":{}}]` {
		t.Errorf("as JSON: %s", sent)
	}
}

func TestOnlyThePersonCanReadIt(t *testing.T) {
	t.Parallel()
	folder := t.TempDir() + "/logs"
	j := open(t, folder)
	add(t, j, `{}`, 1)
	if err := j.Confirmed(1); err != nil {
		t.Fatal(err)
	}
	close(t, j)
	check := func() {
		t.Helper()
		files, _ := os.ReadDir(folder)
		if len(files) != 3 {
			t.Fatalf("%d files", len(files))
		}
		for _, file := range files {
			if info, _ := file.Info(); info.Mode() != 0o600 {
				t.Errorf("%s: %v", file.Name(), info.Mode())
			}
		}
	}
	check()
	if info, _ := os.Stat(folder); info.Mode().Perm() != 0o700 {
		t.Errorf("the folder: %v", info.Mode())
	}
	os.Chmod(filepath.Join(folder, run+".log"), 0o644)
	close(t, open(t, folder))
	check()
}

func TestGroupsStayWithinTheLimits(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	event := `{"text":"` + strings.Repeat("x", 89) + `"}` // 100 bytes
	for i := range 10 {
		add(t, j, event, int64(i+1))
	}
	for _, one := range []struct {
		after int64
		most  Limits
		want  []int64
	}{
		{0, Limits{3, 1000}, []int64{1, 2, 3}},
		{3, Limits{3, 1000}, []int64{4, 5, 6}},
		{0, Limits{10, 200}, []int64{1, 2}},
		{0, Limits{10, 299}, []int64{1, 2}},
		{9, Limits{10, 1000}, []int64{10}},
		{10, Limits{10, 1000}, nil},
		{4, Limits{10, 5}, []int64{5}}, // larger than allowed, but otherwise nothing would ever go on
		{4, Limits{}, []int64{5}},
	} {
		var got []int64
		for _, event := range next(t, j, one.after, one.most) {
			got = append(got, event.Number)
		}
		if !slices.Equal(got, one.want) {
			t.Errorf("after %d, %v: %v, want %v", one.after, one.most, got, one.want)
		}
	}
	for _, after := range []int64{-1, 11} {
		if _, err := j.Next(after, all); !errors.Is(err, ErrNumber) {
			t.Errorf("after %d: %v", after, err)
		}
	}
}

func TestRemembersWhatTheServerHas(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	for i := range 5 {
		add(t, j, `{}`, int64(i+1))
	}
	for _, step := range []struct {
		number, want int64
		wrong        bool
	}{
		{0, 0, false}, {3, 3, false}, {3, 3, false},
		{2, 3, false}, // a late answer
		{6, 3, true}, {-1, 3, true}, {1 << 62, 3, true},
		{5, 5, false},
	} {
		if err := j.Confirmed(step.number); errors.Is(err, ErrNumber) != step.wrong || !step.wrong && err != nil {
			t.Errorf("confirmed %d: %v", step.number, err)
		}
		if got := j.State().Confirmed; got != step.want {
			t.Errorf("after %d: %d, want %d", step.number, got, step.want)
		}
	}
	close(t, j)
	j = open(t, folder)
	if s := j.State(); s.Confirmed != 5 || s.Last != 5 {
		t.Errorf("after a restart: %+v", s)
	}
	if len(next(t, j, 2, all)) != 3 {
		t.Error("confirmed events can't be read again")
	}
}

func TestABrokenConfirmedNumberSendsAgain(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := openFast(t, folder)
	for i := range 23 {
		add(t, j, `{}`, int64(i+1))
	}
	if err := j.Confirmed(12); err != nil {
		t.Fatal(err)
	}
	close(t, j)
	path := filepath.Join(folder, run+".sent")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := [][]byte{[]byte(numberLine(mostNumbers + 1)), nil, []byte("12"), []byte("99999999999999999999"), bytes.Repeat([]byte("1"), 1<<20)}
	for i := range good {
		bad := bytes.Clone(good)
		bad[i] ^= 1
		broken = append(broken, bad, good[:i])
	}
	for _, bad := range broken {
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		j := openFast(t, folder)
		if s := j.State(); s.Confirmed != 0 && s.Confirmed != 12 || s.Last != 23 {
			t.Fatalf("%.30q: %+v", bad, s)
		}
		close(t, j)
	}
}

// If the log lost events that the server has, their numbers must not come back with other events.
func TestNeverUsesConfirmedNumbersAgain(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	for i := range 8 {
		add(t, j, fmt.Sprintf(`{"n":%d}`, i+1), int64(i+1))
	}
	if err := j.Confirmed(8); err != nil {
		t.Fatal(err)
	}
	close(t, j)
	path := filepath.Join(folder, run+".log")
	data, _ := os.ReadFile(path)
	lines := bytes.SplitAfter(data, []byte("\n"))
	if err := os.WriteFile(path, bytes.Join(lines[:5], nil), 0o600); err != nil {
		t.Fatal(err)
	}
	for number := int64(9); number < 11; number++ {
		j = open(t, folder)
		add(t, j, `{"new":true}`, number)
		if events := list(t, j); events[4] != `{"n":5}` || !isNote(events[5]) || !isNote(events[7]) || isNote(events[8]) {
			t.Errorf("events: %q", events)
		}
		close(t, j)
	}
	os.Remove(path)
	j = open(t, folder)
	add(t, j, `{"new":true}`, 11) // number 10 was handed out too
}

// parts runs a slow test in four parts at once.
func parts(t *testing.T, test func(t *testing.T, part int)) {
	t.Parallel()
	for part := range 4 {
		t.Run(fmt.Sprint(part), func(t *testing.T) {
			t.Parallel()
			test(t, part)
		})
	}
}

func TestABrokenLastLineGoesAway(t *testing.T) { parts(t, cutAnywhere) }

func cutAnywhere(t *testing.T, part int) {
	folder := t.TempDir()
	j := openFast(t, folder)
	events := []string{`{"n":"one"}`, `{"n":"two"}`, `{"n":"three"}`}
	ends := []int{}
	path := filepath.Join(folder, run+".log")
	for i, event := range events {
		add(t, j, event, int64(i+1))
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		ends = append(ends, int(info.Size()))
	}
	close(t, j)
	data, _ := os.ReadFile(path)
	for size := part; size < len(data); size += 4 {
		for _, tail := range []string{"", "\x00\x00\x00\x00"} { // zeros can be there after a power cut
			if err := os.WriteFile(path, append(data[:size:size], tail...), 0o600); err != nil {
				t.Fatal(err)
			}
			whole := 0
			for whole < 3 && ends[whole] <= size {
				whole++
			}
			os.Remove(filepath.Join(folder, run+".given")) // nobody has got anything yet
			j := openFast(t, folder)
			same(t, fmt.Sprint("cut at ", size), list(t, j), events[:whole])
			add(t, j, `{}`, int64(whole+1)) // shorter than some of the broken lines
			if data, _ := os.ReadFile(path); !bytes.HasSuffix(data, []byte(" {}\n")) {
				t.Fatalf("cut at %d: the file ends with %q", size, data[max(0, len(data)-30):])
			}
			close(t, j)
			j = openFast(t, folder)
			same(t, fmt.Sprint("cut at ", size, ", then a new one"), list(t, j), append(events[:whole:whole], `{}`))
			close(t, j)
		}
	}
}

// Whatever happens to one byte, the other events stay, and so do their numbers.
func TestABrokenFile(t *testing.T) { parts(t, breakAnywhere) }

func breakAnywhere(t *testing.T, part int) {
	folder := t.TempDir()
	j := openFast(t, folder)
	events := []string{`{"n":"one"}`, `{"n":"two"}`, `{"n":"three"}`}
	for i, event := range events {
		add(t, j, event, int64(i+1))
	}
	close(t, j)
	path := filepath.Join(folder, run+".log")
	data, _ := os.ReadFile(path)
	lines := bytes.SplitAfter(data, []byte("\n"))
	for i := part; i < len(data); i += 4 {
		for _, with := range []byte{data[i] ^ 1, '\n', 0, '9'} {
			if data[i] == with {
				continue
			}
			bad := bytes.Clone(data)
			bad[i] = with
			if err := os.WriteFile(path, bad, 0o600); err != nil {
				t.Fatal(err)
			}
			os.Remove(filepath.Join(folder, run+".given")) // nobody has got anything yet
			j := openFast(t, folder)
			got := list(t, j)
			// Without the end of the second line, the last two look like one. Then the third number is
			// free again. The highest number that was handed out protects it as soon as it may be sent.
			inLast := i >= len(lines[0])+len(lines[1])-1
			switch {
			case inLast && len(got) < 2, !inLast && len(got) != 3:
				t.Fatalf("byte %d is %q: %q", i, with, got)
			}
			for k, event := range got {
				if k < 3 && event == events[k] {
					continue
				}
				// A broken end of a line breaks the next one too.
				start := len(bytes.Join(lines[:min(k, 2)], nil))
				if !isNote(event) || i < start-1 || k < 2 && i >= start+len(lines[k]) {
					t.Fatalf("byte %d is %q: event %d is %q", i, with, k+1, event)
				}
			}
			add(t, j, `{"n":"new"}`, int64(len(got)+1))
			close(t, j)
			j = openFast(t, folder)
			same(t, "after a restart", list(t, j), append(got, `{"n":"new"}`))
			close(t, j)
		}
	}
	for _, junk := range []string{"\n\n\n", "hello\n", "1 00000000 e {}\n", strings.Repeat("\n", 2_000_000)} {
		if err := os.WriteFile(path, []byte(junk), 0o600); err != nil {
			t.Fatal(err)
		}
		j, err := Open(folder, run)
		if err != nil {
			continue // a clear refusal is fine too
		}
		list(t, j)
		close(t, j)
	}
}

// Otherwise a power cut could take back a number that the server already knows.
func TestNothingIsSentBeforeItIsSafe(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	for round := range 2 { // the second time after a restart, when nobody knows what is safe
		syncs, broken := 0, true
		j.sync = func() error {
			syncs++
			if broken {
				return syscall.EIO
			}
			return nil
		}
		if round == 0 {
			add(t, j, `{}`, 1)
		}
		if events, err := j.Next(0, all); err == nil || len(events) != 0 {
			t.Errorf("%d events that aren't safe, %v", len(events), err)
		}
		if j.State().Problem == nil {
			t.Error("nobody can see the problem")
		}
		broken = false
		for range 3 {
			next(t, j, 0, all)
		}
		if syncs != 2 {
			t.Errorf("waited %d times for the disk", syncs)
		}
		close(t, j)
		j = open(t, folder)
	}
}

func TestDamageWhileItIsOpen(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	add(t, j, `{"n":"one"}`, 1)
	add(t, j, `{"n":"two"}`, 2)
	path := filepath.Join(folder, run+".log")
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, bytes.Replace(data, []byte("one"), []byte("eno"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := list(t, j); !isNote(got[0]) || got[1] != `{"n":"two"}` {
		t.Errorf("events: %q", got)
	}
}

func TestAFullLogEndsWithOneNote(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	event := `{"text":"` + strings.Repeat("x", 100_000) + `"}`
	count := int64(0)
	for {
		n, err := j.Append([]byte(event))
		if errors.Is(err, ErrFull) {
			if n != 0 {
				t.Errorf("a refused event has number %d", n)
			}
			break
		}
		if err != nil || n != count+1 || n > 200 {
			t.Fatalf("event %d: %d, %v", count+1, n, err)
		}
		count = n
	}
	if count < 100 {
		t.Errorf("full after only %d events", count)
	}
	for range 2 {
		for range 3 { // small ones would still fit, but the last event is the last
			if _, err := j.Append([]byte(`{}`)); !errors.Is(err, ErrFull) {
				t.Fatalf("append to a full log: %v", err)
			}
		}
		last := next(t, j, count, all)
		if len(last) != 1 || !isNote(string(last[0].Event)) || !strings.Contains(string(last[0].Event), "full") {
			t.Fatalf("%d last events, not one note", len(last))
		}
		if s := j.State(); !s.Full || s.Last != count+1 || s.Missing != 0 || s.Problem != nil {
			t.Errorf("state: %+v", s)
		}
		if err := j.Confirmed(count + 1); err != nil {
			t.Error(err)
		}
		if info, _ := os.Stat(filepath.Join(folder, run+".log")); info.Size() > 10<<20 {
			t.Errorf("%d bytes", info.Size())
		}
		close(t, j)
		j = open(t, folder)
	}
}

// fails lets the next writes fail after a few bytes, as a full disk does.
func (j *Journal) fails(after int, err error) (works func()) {
	write := j.write
	j.write = func(data []byte, at int64) (int, error) {
		n := min(after, len(data)-1)
		if n > 0 {
			write(data[:n], at)
		}
		return n, err
	}
	return func() { j.write = write }
}

func TestADiskThatFillsUp(t *testing.T) {
	t.Parallel()
	for _, after := range []int{0, 1, 5, 20, 1000} {
		for _, stays := range []bool{false, true} { // whether the half line can't be cut off at first
			folder := t.TempDir()
			j := open(t, folder)
			add(t, j, `{"n":"one"}`, 1)
			works := j.fails(after, &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC})
			truncate := j.truncate
			if stays {
				j.truncate = func(int64) error { return syscall.EIO }
			}
			for range 3 {
				if n, err := j.Append([]byte(`{"n":"gone, and this is a rather long one"}`)); n != 0 || !errors.Is(err, ErrDiskFull) && !stays {
					t.Fatalf("a full disk: %d, %v", n, err)
				}
			}
			if s := j.State(); s.Missing != 3 || s.Problem == nil || s.Last != 1 || s.Full {
				t.Errorf("state: %+v", s)
			}
			same(t, "what is there can still be sent", list(t, j), []string{`{"n":"one"}`})
			works()
			j.truncate = truncate
			add(t, j, `{"n":"two"}`, 3)
			if data, _ := os.ReadFile(filepath.Join(folder, run+".log")); data[len(data)-1] != '\n' {
				t.Errorf("a part of the half line is still there")
			}
			if s := j.State(); s.Missing != 3 || s.Problem != nil {
				t.Errorf("state afterwards: %+v", s)
			}
			add(t, j, `{"n":"three"}`, 4)
			close(t, j)
			j = open(t, folder)
			got := list(t, j)
			if len(got) != 4 || !isNote(got[1]) || !strings.Contains(got[1], "3 events") {
				t.Fatalf("events: %q", got)
			}
			same(t, "the others", slices.Delete(got, 1, 2), []string{`{"n":"one"}`, `{"n":"two"}`, `{"n":"three"}`})
		}
	}
}

// On an almost full disk, a note may fit where the next event doesn't.
func TestOneNoteForAllMissingEvents(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	write := j.write
	j.write = func(data []byte, at int64) (int, error) {
		if len(data) > 400 {
			return 0, syscall.ENOSPC
		}
		return write(data, at)
	}
	for range 5 {
		if _, err := j.Append([]byte(`{"text":"` + strings.Repeat("x", 400) + `"}`)); !errors.Is(err, ErrDiskFull) {
			t.Fatal(err)
		}
	}
	if got := list(t, j); len(got) != 0 {
		t.Errorf("notes alone: %q", got)
	}
	add(t, j, `{}`, 2)
	if got := list(t, j); !strings.Contains(got[0], "5 events") {
		t.Errorf("events: %q", got)
	}
}

func TestMissingEventsAreNotedAtTheEnd(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	works := j.fails(3, syscall.ENOSPC)
	j.Append([]byte(`{}`))
	works()
	close(t, j)
	if got := list(t, open(t, folder)); len(got) != 1 || !isNote(got[0]) || !strings.Contains(got[0], "1 event ") {
		t.Errorf("events: %q", got)
	}
}

func TestADiskThatIsFullWhenTheLogIs(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	event := `{"text":"` + strings.Repeat("x", 900_000) + `"}`
	for i := range 11 {
		add(t, j, event, int64(i+1))
	}
	works := j.fails(10, syscall.ENOSPC)
	if _, err := j.Append([]byte(event)); !errors.Is(err, ErrDiskFull) {
		t.Fatalf("append: %v", err)
	}
	works()
	if _, err := j.Append([]byte(event)); !errors.Is(err, ErrFull) {
		t.Fatalf("append: %v", err)
	}
	if got := next(t, j, 11, all); len(got) != 2 || !strings.Contains(string(got[1].Event), "full") {
		t.Errorf("%d last events", len(got))
	}
}

func TestAConfirmedNumberThatCantBeSaved(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	add(t, j, `{}`, 1)
	blocked := filepath.Join(folder, run+".sent.new")
	if err := os.MkdirAll(blocked+"/x", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := j.Confirmed(1); err == nil || errors.Is(err, ErrNumber) {
		t.Fatalf("confirmed: %v", err)
	}
	if s := j.State(); s.Confirmed != 1 || s.Problem == nil {
		t.Errorf("state: %+v", s)
	}
	os.RemoveAll(blocked)
	close(t, j)
	if s := open(t, folder).State(); s.Confirmed != 1 {
		t.Errorf("closing didn't save it: %+v", s)
	}
}

func TestRefusesWhatIsNoEvent(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	for _, bad := range []string{"", " ", "x", `"text"`, "[]", "null", "{", "{}{}", "{}\n{}", `{"text":"` + strings.Repeat("x", 2<<20) + `"}`} {
		if n, err := j.Append([]byte(bad)); err == nil {
			t.Errorf("%.20q got number %d", bad, n)
		}
	}
	if s := j.State(); s.Last != 0 || s.Problem != nil {
		t.Errorf("state: %+v", s)
	}
}

func TestNamesThatArentRuns(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	os.WriteFile(root+"/other.log", []byte("mine"), 0o600)
	for _, bad := range []string{"", ".", "..", "../other", "a/b", "a.b", "-a", "a b", "a\n", "é", strings.Repeat("a", 65)} {
		if _, err := Open(root+"/logs", bad); err == nil {
			t.Errorf("%q was opened", bad)
		}
		if err := Remove(root+"/logs", bad); err == nil {
			t.Errorf("%q was removed", bad)
		}
	}
	if _, err := Open("logs", run); err == nil {
		t.Error("a folder without its full path was accepted")
	}
	if data, _ := os.ReadFile(root + "/other.log"); string(data) != "mine" {
		t.Error("another file changed")
	}
}

func TestAFileThatIsTooLarge(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, run+".log"), make([]byte, 10<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(folder, run); err == nil || errors.Is(err, ErrBusy) {
		t.Errorf("open: %v", err)
	}
	if err := Remove(folder, run); err != nil {
		t.Error(err)
	}
}

func TestALineThatIsThereTwice(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	add(t, j, `{"n":"one"}`, 1)
	add(t, j, `{"n":"two"}`, 2)
	close(t, j)
	path := filepath.Join(folder, run+".log")
	data, _ := os.ReadFile(path)
	lines := bytes.SplitAfter(data, []byte("\n"))
	os.WriteFile(path, slices.Concat(lines[0], lines[0], lines[1]), 0o600)
	same(t, "events", list(t, open(t, folder)), []string{`{"n":"one"}`, `{"n":"two"}`})
}

// The last note has its own room, however exactly the events fill the rest.
func TestTheLastNoteAlwaysFits(t *testing.T) {
	t.Parallel()
	for _, left := range []int64{0, 10, spare - 1, spare, spare + 1} {
		folder := t.TempDir()
		j := open(t, folder)
		for range 11 {
			if _, err := j.Append([]byte(`{"text":"` + strings.Repeat("x", 900_000) + `"}`)); err != nil {
				t.Fatal(err)
			}
		}
		empty := int64(len(encode(12, eventKind, []byte(`{"text":""}`))))
		_, err := j.Append([]byte(`{"text":"` + strings.Repeat("x", int(mostBytes-left-j.end-empty)) + `"}`))
		if fits := left >= spare; fits != (err == nil) || !fits && !errors.Is(err, ErrFull) {
			t.Errorf("%d bytes left: %v", left, err)
		}
		if _, err := j.Append([]byte(`{"text":"` + strings.Repeat("x", 1000) + `"}`)); !errors.Is(err, ErrFull) || !j.State().Full {
			t.Errorf("%d bytes left, then one more: %v", left, err)
		}
		if info, _ := os.Stat(filepath.Join(folder, run+".log")); info.Size() > 10<<20 {
			t.Errorf("%d bytes left: the file has %d", left, info.Size())
		}
	}
}

// Someone may remove the file, and a third one start a new one, just before we lock the old one.
func TestTheLockIsForTheRightFile(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/log"
	var inside sync.Mutex
	var wait sync.WaitGroup
	for range 6 {
		wait.Go(func() {
			for range 1500 {
				file, err := take(path, os.O_CREATE)
				if errors.Is(err, ErrBusy) {
					continue
				}
				if err != nil {
					t.Error(err)
					return
				}
				if !inside.TryLock() {
					t.Error("two have the same file")
					release(file)
					return
				}
				time.Sleep(10 * time.Microsecond)
				inside.Unlock()
				os.Remove(path) // from here on, the name is free for others
				release(file)
			}
		})
	}
	wait.Wait()
}

func TestDoesntCreateThroughALink(t *testing.T) {
	t.Parallel()
	folder, other := t.TempDir(), t.TempDir()+"/other"
	if err := os.Symlink(other, filepath.Join(folder, run+".log")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(folder, run); err == nil {
		t.Error("a link was opened")
	}
	if _, err := os.Lstat(other); err == nil {
		t.Error("a file appeared elsewhere")
	}
}

func TestDoesntFollowLinks(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	other := t.TempDir() + "/other"
	os.WriteFile(other, []byte("mine"), 0o644)
	for _, end := range []string{".log", ".sent.new", ".given"} {
		link := filepath.Join(folder, run+end)
		if err := os.Symlink(other, link); err != nil {
			t.Fatal(err)
		}
		if j, err := Open(folder, run); err == nil {
			j.Append([]byte(`{}`))
			j.Next(0, all)
			j.Confirmed(1)
			j.Close()
		}
		if _, err := RemoveOlder(folder, time.Now().Add(time.Hour)); err != nil {
			t.Error(err)
		}
		os.Remove(link)
		info, _ := os.Stat(other)
		if data, _ := os.ReadFile(other); string(data) != "mine" || info.Mode() != 0o644 {
			t.Errorf("%s: the other file changed: %.40q, %v", end, data, info.Mode())
		}
	}
}

func TestOnlyOneCanOpenARun(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	j := open(t, folder)
	add(t, j, `{}`, 1)
	if _, err := Open(folder, run); !errors.Is(err, ErrBusy) {
		t.Errorf("a second one: %v", err)
	}
	if err := Remove(folder, run); !errors.Is(err, ErrBusy) {
		t.Errorf("remove: %v", err)
	}
	if removed, err := RemoveOlder(folder, time.Now().Add(time.Hour)); err != nil || len(removed) != 0 {
		t.Errorf("remove older: %v, %v", removed, err)
	}
	other, err := Open(folder, "APP-12-2")
	if err != nil {
		t.Fatalf("another run: %v", err)
	}
	close(t, other)
	close(t, j)
	same(t, "events", list(t, open(t, folder)), []string{"{}"})
}

func TestManyOpenersAndRemovers(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	var inside sync.Mutex
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			for range 60 {
				if err := Remove(folder, run); err != nil && !errors.Is(err, ErrBusy) {
					t.Error(err)
				}
				j, err := Open(folder, run)
				if errors.Is(err, ErrBusy) {
					continue
				}
				if err != nil {
					t.Error(err)
					return
				}
				if !inside.TryLock() {
					t.Error("two have the same run open")
					j.Close()
					return
				}
				last := j.State().Last
				if n, err := j.Append([]byte(`{}`)); err != nil || n != last+1 {
					t.Errorf("append: %d, %v", n, err)
				}
				if _, err := os.Stat(filepath.Join(folder, run+".log")); err != nil {
					t.Errorf("the open log was removed: %v", err)
				}
				inside.Unlock()
				if err := j.Close(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wait.Wait()
}

func TestWritesAndSendsAtOnce(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	const count = 300
	var wait sync.WaitGroup
	for range 3 {
		wait.Go(func() {
			for range count / 3 {
				if _, err := j.Append([]byte(`{"text":"some words"}`)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	after, until := int64(0), time.Now().Add(time.Minute)
	for after < count && time.Now().Before(until) {
		for _, event := range next(t, j, after, Limits{7, 1000}) {
			if event.Number != after+1 {
				t.Fatalf("%d comes after %d", event.Number, after)
			}
			after++
		}
		if err := j.Confirmed(after); err != nil {
			t.Fatal(err)
		}
	}
	wait.Wait()
	if s := j.State(); s.Last != count || s.Confirmed != count {
		t.Errorf("state: %+v", s)
	}
}

func TestClosed(t *testing.T) {
	t.Parallel()
	j := open(t, t.TempDir())
	add(t, j, `{}`, 1)
	close(t, j)
	close(t, j)
	_, appended := j.Append([]byte(`{}`))
	_, read := j.Next(0, all)
	for _, err := range []error{appended, read, j.Confirmed(1)} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("after closing: %v", err)
		}
	}
	if s := j.State(); s.Last != 1 {
		t.Errorf("state: %+v", s)
	}
}

func TestRemove(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	for _, name := range []string{run, "APP-12-10"} {
		j, err := Open(folder, name)
		if err != nil {
			t.Fatal(err)
		}
		add(t, j, `{}`, 1)
		if err := j.Confirmed(1); err != nil {
			t.Fatal(err)
		}
		close(t, j)
	}
	os.WriteFile(filepath.Join(folder, run+".sent.new"), []byte("half"), 0o600)
	for range 2 { // the second time, nothing is left to do
		if err := Remove(folder, run); err != nil {
			t.Fatal(err)
		}
	}
	same(t, "files", names(folder), []string{"APP-12-10.given", "APP-12-10.log", "APP-12-10.sent"})
	if err := Remove(folder+"/missing", run); err != nil {
		t.Error(err)
	}
	add(t, open(t, folder), `{}`, 1)
}

func names(folder string) (names []string) {
	files, _ := os.ReadDir(folder)
	for _, file := range files {
		names = append(names, file.Name())
	}
	return names
}

func TestRemoveOlder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	limit := time.Now().Add(-90 * 24 * time.Hour)
	for name, age := range map[string]time.Duration{"old": -time.Hour, "new": time.Hour, "exact": 0} {
		j, err := Open(folder, name)
		if err != nil {
			t.Fatal(err)
		}
		add(t, j, `{}`, 1)
		if err := j.Confirmed(1); err != nil {
			t.Fatal(err)
		}
		close(t, j)
		if err := os.Chtimes(filepath.Join(folder, name+".log"), limit.Add(age), limit.Add(age)); err != nil {
			t.Fatal(err)
		}
	}
	for _, other := range []string{"notes.txt", "a b.log", "processes.json"} {
		os.WriteFile(filepath.Join(folder, other), nil, 0o600)
		os.Chtimes(filepath.Join(folder, other), limit.Add(-time.Hour), limit.Add(-time.Hour))
	}
	os.Mkdir(filepath.Join(folder, "folder.log"), 0o700)
	os.Chtimes(filepath.Join(folder, "folder.log"), limit.Add(-time.Hour), limit.Add(-time.Hour))
	// Looking at an old log doesn't make it younger.
	j, err := Open(folder, "old")
	if err != nil {
		t.Fatal(err)
	}
	next(t, j, 0, all)
	close(t, j)
	removed, err := RemoveOlder(folder, limit)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "removed", removed, []string{"old"})
	same(t, "files", names(folder), []string{"a b.log", "exact.given", "exact.log", "exact.sent", "folder.log", "new.given", "new.log", "new.sent", "notes.txt", "processes.json"})
	if removed, err := RemoveOlder(folder+"/missing", limit); err != nil || len(removed) != 0 {
		t.Errorf("no folder: %v, %v", removed, err)
	}
}

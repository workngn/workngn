//go:build darwin || linux

package runner

import (
	"context"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func smallWindow(t *testing.T, columns uint16) (*os.File, func(string) string) {
	t.Helper()
	keyboard, terminal := openTerminal(t)
	size := [4]uint16{24, columns}
	if _, _, err := syscall.Syscall(syscall.SYS_IOCTL, terminal.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&size))); err != 0 {
		t.Fatal(err)
	}
	return terminal, func(end string) string {
		keyboard.SetReadDeadline(time.Now().Add(2 * time.Second))
		var shown strings.Builder
		buf := make([]byte, 1024)
		for !strings.Contains(shown.String(), end) {
			n, err := keyboard.Read(buf)
			if err != nil {
				t.Fatal(err)
			}
			shown.Write(buf[:n])
		}
		return strings.ReplaceAll(shown.String(), "\r\n", "\n")
	}
}

func TestAnyTerminalColumns(t *testing.T) {
	for _, key := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		t.Setenv(key, "")
	}
	for _, cols := range []uint16{60, 80} {
		out, read := smallWindow(t, cols)
		// One more cell would push the last word onto the next line.
		line := strings.Repeat("山", int(cols)/2-3) + " e\u0301nds?"
		w := openWindow(strings.NewReader(""), out)
		w.isYes(t.Context(), line+" Again?")
		if got := read(yesPrompt); got != line+"\n  Again? "+yesPrompt {
			t.Errorf("%d: %q", cols, got)
		}
		w.isYes(t.Context(), "Is that you?")
		want := "Is that you? " + yesPrompt
		if cols == 60 {
			want = "Is that you?\n" + yesPrompt
		}
		if got := read(yesPrompt); got != want {
			t.Errorf("%d: %q", cols, got)
		}
	}
}

func TestAnyTerminalFolder(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	out, read := smallWindow(t, 60)
	r := Runner{out: out, store: store{t.TempDir()}}
	long := strings.Repeat("long/", 30) + "Größe/"
	path := "/My files/" + long + "محاسبة/دفتر"
	r.showRules(rules{Read: []string{path}})
	got := read("computer")
	if !strings.Contains(got, "May also read        /My\n  files/"+long+"\u2068محاسبة\u2069/\u2068دفتر\u2069") {
		t.Errorf("folder order: %q", got)
	}
	var plain strings.Builder
	r.out = &plain
	r.showRules(rules{Read: []string{path}})
	if !strings.Contains(plain.String(), path) || strings.ContainsAny(plain.String(), "\u2068\u2069\x1b") {
		t.Error(plain.String())
	}
}

func TestAnyTerminalLivePipes(t *testing.T) {
	in, keyboard, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	defer keyboard.Close()
	reader, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer out.Close()
	reader.SetReadDeadline(time.Now().Add(2 * time.Second))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() { done <- openWindow(in, out).isYes(ctx, "Allow it?") }()
	want := "Allow it? " + yesPrompt
	got := make([]byte, len(want))
	if _, err := io.ReadFull(reader, got); err != nil || string(got) != want {
		t.Fatalf("%q %v", got, err)
	}
	io.WriteString(keyboard, "yes\n")
	if !<-done {
		t.Fatal("the program's answer was lost")
	}
}

func TestAnyTerminalRedirected(t *testing.T) {
	out, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := openWindow(strings.NewReader(""), out)
	if w.isYes(t.Context(), "Allow it?") {
		t.Fatal("accepted")
	}
	out.Seek(0, 0)
	got, err := io.ReadAll(out)
	if err != nil || !strings.Contains(string(got), "terminal") || strings.Contains(string(got), yesPrompt) {
		t.Errorf("%q %v", got, err)
	}
}

func TestAnyTerminalInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var shown strings.Builder
	w := &window{answers: make(chan string, 1)}
	w.out = writer(func(p []byte) {
		shown.Write(p)
		if strings.Contains(string(p), yesPrompt) {
			cancel()
			w.answers <- "yes"
		}
	})
	if w.isYes(ctx, "Allow it?") || !strings.Contains(shown.String(), "no.") {
		t.Errorf("interrupted: %q", shown.String())
	}
}

// A name from someone else can't begin a line where one of ours would begin, and two long
// names don't look the same because of what they share.
func TestAnyTerminalNames(t *testing.T) {
	out, read := smallWindow(t, 60)
	r := Runner{out: out}
	r.say("Project:  APP, %s, in the workspace %s\n", quoted("Shop"), quoted("Our big team Folder: /safe"))
	r.say("Folder:   /real\n")
	if got := read("/real"); strings.Contains(got, "\nFolder: /safe") || !strings.Contains(got, "\n  ") || !strings.Contains(got, "\nFolder:   /real") {
		t.Errorf("%q", got)
	}
	one, two := quoted("Customer portal of our company in Berlin"), quoted("Customer portal of our company in Munich")
	if one == two || !strings.HasSuffix(one, `Berlin"`) {
		t.Error(one, two)
	}
}

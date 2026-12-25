//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// However the typing ends: the terminal shows letters again, shows no part of the key, and keeps nothing
// that a shell would run and remember afterwards.
func TestHiddenKey(t *testing.T) {
	const key = "sk-ant-api03-made-up_KEY-0123456789-0123456789"
	const incomplete = "This isn't a complete API key. Nothing was started."
	for name, test := range map[string]struct {
		typed, want, says string
		signal            syscall.Signal
	}{
		"one line":                     {typed: key + "\n", want: key},
		"spaces around it":             {typed: " " + key + " \n", want: key},
		"two lines":                    {typed: key[:20] + "\n" + key[20:] + "\n", says: incomplete},
		"two lines, the first fits":    {typed: key[:35] + "\n" + key[35:] + "\n", says: incomplete},
		"two lines, no Enter":          {typed: key[:35] + "\n" + key[35:], says: incomplete},
		"an empty line before the key": {typed: "\n" + key + "\n", says: "no key"},
		"something else":               {typed: "made-up words\n", says: incomplete},
		"nothing":                      {typed: "\n", says: "no key"},
		"Ctrl+C":                       {typed: key[:30], says: "stopped", signal: syscall.SIGINT},
		"Ctrl+backslash":               {typed: key[:30], says: "stopped", signal: syscall.SIGQUIT},
		"Ctrl+Z":                       {typed: key[:30], says: "stopped", signal: syscall.SIGTSTP},
	} {
		keyboard, terminal := openTerminal(t)
		stty := func(modes ...string) string {
			cmd := exec.Command("stty", modes...)
			cmd.Stdin = terminal
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v %s", name, err, out)
			}
			return string(out)
		}
		before := stty("-g")
		got, says := askedFor(t, terminal, func(program *os.Process) {
			keyboard.WriteString(test.typed)
			if test.signal != 0 {
				time.Sleep(50 * time.Millisecond)
				program.Signal(test.signal)
			}
		})
		if got != test.want || (says == "") != (test.want != "") || !strings.HasPrefix(says, test.says) {
			t.Errorf("%s: %q, %q", name, got, says)
		}
		if strings.Contains(says, "sk-ant") || strings.Contains(says, "made-up") {
			t.Errorf("%s: the error shows a part of the key", name)
		}
		if after := stty("-g"); after != before {
			t.Errorf("%s: the terminal was changed from %s to %s", name, before, after)
		}
		stty("-icanon", "min", "0", "time", "2")
		if left := readNow(terminal); left != "" {
			t.Errorf("%s: a shell would get %q", name, left)
		}
		keyboard.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		shown := make([]byte, 1000)
		if n, _ := keyboard.Read(shown); strings.ContainsAny(string(shown[:n]), "sk0123456789") {
			t.Errorf("%s: the terminal shows %q", name, shown[:n])
		}
	}
}

// askedFor asks for a key in a program of its own, as in real life. After a signal, the program still waits
// for the terminal while it ends. Here that would go on, and Linux lets nobody else read meanwhile.
func askedFor(t *testing.T, terminal *os.File, typing func(program *os.Process)) (key, says string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "hidden")
	cmd.Stdin = terminal
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	answers := json.NewDecoder(out)
	var asks bool
	if err := answers.Decode(&asks); err == nil {
		typing(cmd.Process)
	}
	var answer [2]string
	err = answers.Decode(&answer)
	if err := errors.Join(err, cmd.Wait()); err != nil {
		t.Fatalf("the program that asks: %v", err)
	}
	return answer[0], answer[1]
}

// askHidden is that program. It says when it asks, and then what it got.
func askHidden() {
	answers := json.NewEncoder(os.Stdout)
	key, err := hidden(os.Stdin, func() { answers.Encode(true) })
	answer := [2]string{key}
	if err != nil {
		answer[1] = err.Error()
	}
	answers.Encode(answer)
}

func readNow(terminal *os.File) string {
	text := make([]byte, 1000)
	n, _ := syscall.Read(int(terminal.Fd()), text)
	return string(text[:max(n, 0)])
}

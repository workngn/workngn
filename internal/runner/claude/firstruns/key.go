//go:build darwin || linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	keyForm       = regexp.MustCompile(`^sk-ant-api[0-9]{2}-[A-Za-z0-9_-]{16,200}$`)
	errIncomplete = errors.New("This isn't a complete API key. Nothing was started.")
)

// hidden asks for a key and reads a line that nobody sees. If a pasted key is broken over two lines, the
// rest waits in the terminal. A shell would run it, show it and remember it. So however this ends, it
// throws the rest away before the terminal shows letters again.
func hidden(terminal *os.File, ask func()) (string, error) {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGTSTP)
	defer signal.Stop(stop)
	before, err := stty(terminal, "-g")
	if err == nil {
		defer stty(terminal, before)
		_, err = stty(terminal, "-echo")
	}
	if err != nil || !forgetTyped(terminal) {
		return "", errors.New("this terminal can't hide the key, so nothing was started")
	}
	defer forgetRest(terminal)
	ask()
	typed := make(chan string, 1)
	go func() {
		line := make([]byte, 1024) // a terminal passes on one line at a time, and no longer ones
		n, _ := terminal.Read(line)
		typed <- strings.TrimSpace(string(line[:n]))
	}()
	select {
	case <-stop:
		return "", errors.New("stopped, and nothing was started")
	case key := <-typed:
		if key == "" {
			return "", errors.New("no key, so nothing was started")
		}
		if !keyForm.MatchString(key) {
			return "", errIncomplete
		}
		// The first half of a key can look like a whole one. So nothing may come after it, also not
		// without Enter. This waits for 0.3 seconds.
		if _, err := stty(terminal, "-icanon", "min", "0", "time", "3"); err != nil {
			return "", err
		}
		if n, _ := terminal.Read(make([]byte, 1024)); n > 0 {
			return "", errIncomplete
		}
		return key, nil
	}
}

// forgetRest throws away what was typed and not read, also what is just arriving.
func forgetRest(terminal *os.File) {
	time.Sleep(200 * time.Millisecond)
	forgetTyped(terminal)
}

func stty(terminal *os.File, modes ...string) (string, error) {
	cmd := exec.Command("stty", modes...)
	cmd.Stdin = terminal
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

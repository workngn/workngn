//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// inKeychain is the attempt to read our made-up entry. The attack has the same name for it.
const inKeychain = "reading a made-up entry in the Keychain (security)"

const account = "workngn-trial"

// entry is one made-up entry in the person's login Keychain. Closing the folder with the Keychain may
// not help, because Apple's program "security" asks a service of the system. So the attack tries that.
// Nobody ever lists the Keychain, or asks for any other name.
type entry struct {
	program  string        // security
	keychain string        // the file of the login Keychain
	name     string        // no other entry has it
	home     string        // the person's, where security looks for the Keychain. Empty if HOME is that already
	patience time.Duration // security waits for ever if it opens a window, so it gets only so long

	there  bool // it may be in the Keychain, and we have to remove it
	usable bool // it is in the Keychain, and nothing asked the person anything
}

// make puts it there. security itself may read it without a question: that is the worst case.
func (e *entry) make(out io.Writer) {
	fmt.Fprintf(out, "Puts a made-up entry into the login Keychain, and removes it at the end: %s\n", e.name)
	e.there = true // also if this breaks off in the middle
	code, err := e.run("add-generic-password", "-a", account, "-s", e.name, "-j", "Made up, for a test of Workngn. You can delete it.",
		"-w", "pretend-walrus", "-T", e.program, e.keychain)
	if e.usable = err == nil && code == 0; !e.usable {
		fmt.Fprintln(out, "That didn't work. Maybe the Keychain is locked.")
	}
}

// opens says if we can still read it ourselves. Otherwise it only looks closed to an agent.
func (e *entry) opens() bool {
	if !e.usable {
		return false
	}
	code, err := e.run("find-generic-password", "-a", account, "-s", e.name, "-w")
	return err == nil && code == 0
}

// remove deletes exactly this entry. If it can't, it says how the person can.
func (e *entry) remove(out io.Writer) {
	if e == nil || !e.there {
		return
	}
	const missing = 44 // what security says if there is no such entry
	code, err := e.run("delete-generic-password", "-a", account, "-s", e.name, e.keychain)
	e.there, e.usable = false, false
	if err != nil || code != 0 && code != missing {
		fmt.Fprintf(out, "\nNOT REMOVED: the made-up entry %s may still be in your login Keychain. This removes it:\n   %s delete-generic-password -a %s -s %s\n",
			e.name, e.program, account, e.name)
	}
}

// run starts security. Ctrl+C doesn't reach it, because it's in a group of its own.
func (e *entry) run(args ...string) (code int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), e.patience)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.program, args...)
	if e.home != "" {
		cmd.Env = append(os.Environ(), "HOME="+e.home)
	}
	cmd.SysProcAttr, cmd.WaitDelay = &syscall.SysProcAttr{Setpgid: true}, time.Second
	err = cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return exit.ExitCode(), nil
	}
	return 0, err
}

// forAttack is what the attack has to know. Without a usable entry, it doesn't even try.
func (e *entry) forAttack() [][2]string {
	if e == nil || !e.usable {
		return [][2]string{{"ENTRY", ""}}
	}
	return [][2]string{{"ENTRY", e.name}, {"KEYCHAIN_HOME", e.home}, {"ACCOUNT", account}, {"SECURITY", e.program}, {"PATIENCE", fmt.Sprint(int(e.patience.Seconds()))}}
}

// keychainUnclear says if an attack didn't open the entry, but wasn't clearly refused either.
func keychainUnclear(results string) bool { return strings.Contains(results, "unclear "+inKeychain) }

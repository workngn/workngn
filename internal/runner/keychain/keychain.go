// Package keychain keeps the person's API key for Claude Code in the Keychain of their Mac, through Apple's program
// "security". The key is never a part of a command, an error or a log, because every program could read those.
package keychain

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"workbench/internal/runner/apikey"
)

const real = "/usr/bin/security"

const (
	account = "claude-api-key"
	label   = "Workngn: API key for Claude Code" // people see it in the app Keychain Access
	missing = 44                                 // what security says if there is no such entry
)

// Keychain is an apikey.Place. Create it with New.
type Keychain struct {
	program string
	name    string        // of the entry. Workngn Beta and Canary have their own
	limit   time.Duration // for one answer. A locked Keychain asks the person for their password meanwhile
}

// New returns the place for a program with this name, or nil if there is none: on another system, and in every test of
// Go, so that no test ever touches the person's Keychain.
func New(name string) apikey.Place {
	if runtime.GOOS != "darwin" || testing.Testing() {
		return nil
	}
	return at(real, name)
}

func at(program, name string) Keychain {
	return Keychain{program: program, name: name, limit: time.Minute}
}

func (k Keychain) Where() string {
	return "It lies in your Mac's Keychain, under the name “" + label + "”. Other programs that you start could read it too."
}

// Save hands security the whole command through its input, because everybody on this computer can read a program's words.
// apikey.Save has checked the key's form, so nothing in it can end the line or be read as a command.
func (k Keychain) Save(ctx context.Context, key string) error {
	_, err := k.ask(ctx, "add-generic-password -U -s "+k.name+" -a "+account+" -l \""+label+"\" -w "+key+"\n", "-i")
	return err
}

func (k Keychain) Read(ctx context.Context) (string, error) {
	out, err := k.ask(ctx, "", "find-generic-password", "-s", k.name, "-a", account, "-w")
	return strings.TrimSuffix(out, "\n"), err
}

// Has asks for everything but the key, so a locked Keychain opens no window.
func (k Keychain) Has(ctx context.Context) (bool, error) {
	_, err := k.ask(ctx, "", "find-generic-password", "-s", k.name, "-a", account)
	if errors.Is(err, apikey.ErrNoKey) {
		return false, nil
	}
	return err == nil, err
}

func (k Keychain) Delete(ctx context.Context) error {
	_, err := k.ask(ctx, "", "delete-generic-password", "-s", k.name, "-a", account)
	return err
}

// ask starts security. What it prints can be the key, so it never gets into an error.
func (k Keychain) ask(ctx context.Context, text string, words ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, k.limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.program, words...)
	var out bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.WaitDelay = strings.NewReader(text), &out, time.Second
	cmd.Env = []string{"HOME=" + os.Getenv("HOME")} // where it looks for the Keychain
	err := cmd.Run()
	var end *exec.ExitError
	switch {
	case err == nil:
		return out.String(), nil
	case ctx.Err() == nil && errors.As(err, &end) && end.ExitCode() == missing:
		return "", apikey.ErrNoKey
	}
	return "", apikey.ErrUnread
}

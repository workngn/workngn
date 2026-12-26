package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"workbench/internal/api"
	"workbench/internal/runner/apikey"
)

// The person's own API key for Claude Code. They enter it here, on their computer, in a terminal or in
// the app's own window. The server only hears whether there is one.

const aboutTheKey = "Agents on this computer will use your API key for Claude Code. Every run costs money on it, also a run that someone else starts with an agent you share. " +
	"We recommend a key only for this, with a spending limit, from https://platform.claude.com. The key never leaves this computer, except to Anthropic."

const keyStillWorks = "It still works at Anthropic until you delete it there too: https://platform.claude.com"

// APIKey returns the person's key. Call it once, right before a run. The error is apikey.ErrNoKey or
// apikey.ErrUnread, and never contains a part of the key.
func (r *Runner) APIKey(ctx context.Context) (string, error) {
	key, err := apikey.Read(ctx, r.keys)
	if err == nil {
		r.usedKeys.add(key)
	}
	return key, err
}

// usedKeys are the API keys and the agents' secrets that this program has read since its start. The person can
// replace or delete one while an agent works, and a file of that agent can still hold it. All of them count for
// every run, because the next one can work in the same copy.
type usedKeys struct {
	mu   sync.Mutex
	all  []string
	runs map[string]bool // those whose secrets are all in here, see secretNotes
}

func (u *usedKeys) add(key string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !slices.Contains(u.all, key) {
		u.all = append(u.all, key)
	}
}

func (u *usedKeys) list() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.all)
}

// knowSecretsOf notes that this program is about to hear every secret of a run.
func (u *usedKeys) knowSecretsOf(run string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.runs == nil {
		u.runs = map[string]bool{}
	}
	u.runs[run] = true
}

func (u *usedKeys) knowsSecretsOf(run string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.runs[run]
}

func (r *Runner) secretNotes() *secretNotes {
	return &secretNotes{filepath.Join(r.store.folder, "secrets-given"), r.usedKeys}
}

// values are the keys that must stay on this computer: its own, the person's API keys, and the agents' secrets.
// If nobody can say whether there is an API key, that is an error. So is one of the runs whose secrets were lost.
func (r *Runner) values(own Key) func(ctx context.Context, runs []string) ([]string, error) {
	return func(ctx context.Context, runs []string) ([]string, error) {
		_, err := r.APIKey(ctx)
		if errors.Is(err, apikey.ErrNoKey) {
			err = nil
		}
		_, _, other := r.companyKey(ctx)
		if errors.Is(other, apikey.ErrNoKey) {
			other = nil
		}
		_, kimis := r.kimiKey(ctx)
		if errors.Is(kimis, apikey.ErrNoKey) {
			kimis = nil
		}
		return append(r.usedKeys.list(), own.reveal()), errors.Join(err, other, kimis, r.secretNotes().check(runs...))
	}
}

func (r *Runner) hasKey(ctx context.Context) api.KeyState { return lookForKey(ctx, r.keys) }

// lookForKey looks whether a key lies there, without reading it.
func lookForKey(ctx context.Context, place apikey.Place) api.KeyState {
	if place == nil {
		return api.KeyUnsupported
	}
	there, err := place.Has(ctx)
	switch {
	case err != nil:
		return api.KeyUnknown
	case there:
		return api.KeyThere
	}
	return api.KeyMissing
}

var errNoPlace = ending{"noPlace", "this version of the runner can't keep an API key on this computer yet"}

// EnterKey asks for the key and keeps it, in the place of an older one.
func (r *Runner) EnterKey(ctx context.Context) error {
	if r.keys == nil {
		return errNoPlace
	}
	saved := r.hasKey(ctx)
	about := aboutTheKey + " " + r.keys.Where()
	r.say("%s\n", about)
	if saved == api.KeyThere {
		r.say("There is a key already. A new one takes its place.\n")
	}
	var key string
	var err error
	if r.app != nil {
		key, err = r.askAppForKey(ctx, fields{"saved": saved, "text": about})
	} else {
		key, err = r.typedKey(ctx)
	}
	if err != nil {
		return err
	}
	if key = strings.TrimSpace(key); key == "" {
		return ending{"refused", "nothing was changed"}
	}
	err = apikey.Save(ctx, r.keys, key)
	if errors.Is(err, apikey.ErrBadKey) {
		return ending{"badKey", err.Error() + ". Nothing was changed"}
	}
	if err != nil {
		return err
	}
	r.say("The key is saved. %s To delete it, run: %s key --delete\n", r.keys.Where(), ProgramName())
	r.tellTools(ctx)
	return nil
}

// DeleteKey removes the key from this computer. The app asks the person first.
func (r *Runner) DeleteKey(ctx context.Context) error {
	if r.keys == nil {
		return errNoPlace
	}
	if err := apikey.Delete(ctx, r.keys); err != nil {
		return err
	}
	r.say("The key is deleted from this computer. No new run starts without one.\n%s\n", keyStillWorks)
	if r.app != nil {
		r.app.but = keyStillWorks + "."
	}
	r.tellTools(ctx)
	return nil
}

// typedKey asks in the terminal. What is typed stays invisible. A key from another program isn't taken,
// because it would stand in that command.
func (r *Runner) typedKey(ctx context.Context) (string, error) {
	terminal, ok := r.in.(*os.File)
	if !ok {
		return "", errors.New("the key can only be typed in a terminal")
	}
	more, show, err := hideTyped(terminal)
	if err != nil {
		return "", errors.New("the key can only be typed in a terminal")
	}
	defer show()
	fmt.Fprint(r.out, "Your API key (it stays invisible): ")
	defer fmt.Fprintln(r.out)
	typed := make(chan string, 1)
	go func() {
		line := make([]byte, 1024) // a terminal passes on one line at a time, and no longer ones
		n, _ := terminal.Read(line)
		text, whole := strings.CutSuffix(string(line[:n]), "\n")
		if !whole {
			text = ""
		}
		typed <- text
	}()
	select {
	case <-ctx.Done():
		return "", ending{"stopped", "nothing was changed"}
	case key := <-typed:
		// The first line of a broken key can look like a whole one.
		if key != "" && more() {
			return "", ending{"badKey", "this isn't a complete API key. Nothing was saved. Paste it in one line"}
		}
		return key, nil
	}
}

// askAppForKey lets the app ask in its own window. An empty key means that the person changed their mind.
func (r *Runner) askAppForKey(ctx context.Context, question fields) (string, error) {
	r.app.askingKey <- struct{}{}
	r.tell("keyQuestion", question)
	select {
	case <-ctx.Done():
		return "", ending{"stopped", "nothing was changed"}
	case key := <-r.app.keys:
		return key, nil
	}
}

// tellTools lets the server know at once whether there is a key now. If that fails, the next check does it.
func (r *Runner) tellTools(ctx context.Context) {
	computer, err := r.connectedComputer()
	if err != nil {
		return
	}
	if r.serverAt(computer.Server, computer.Key).saveTools(ctx, r.toolsForServer(ctx)) == nil {
		return
	}
	const old = "The page shows the change after the next check."
	r.say("%s\n", old)
	if r.app != nil {
		r.app.but = strings.TrimSpace(r.app.but + " " + old)
	}
}

// mentionKey is for the end of a connection. The key belongs to the person, not to the workspace.
func (r *Runner) mentionKey(ctx context.Context) {
	if r.hasKey(ctx) == api.KeyThere {
		r.say("Your API key for Claude Code is still on this computer. To delete it, run: %s key --delete\n", ProgramName())
	}
	for _, of := range []keyUser{r.forOpenCode(), r.forKimi()} {
		if of.place == nil {
			continue
		}
		if there, err := of.place.Has(ctx); err == nil && there {
			r.say("Your API key for %s is still on this computer. To delete it, run: %s --delete\n", of.tool, of.command)
		}
	}
}

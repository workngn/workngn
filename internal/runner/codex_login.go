package runner

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"regexp"

	"workbench/internal/api"
	"workbench/internal/runner/codex"
)

var codexTicket = regexp.MustCompile("^[A-Z][A-Z0-9]{0,19}-[1-9][0-9]{0,18}$")

// A later connection to a workspace with the same name must never claim
// an earlier sign-in. The local connection key is random and never sent to Codex.
func (r *Runner) loginFor(ticket string) (string, error) {
	if !codexTicket.MatchString(ticket) {
		return "", errors.New("give a ticket number such as APP-1")
	}
	c, err := r.store.load()
	if err != nil {
		return "", err
	}
	if c == nil || c.Unfinished {
		return "", notConnected()
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Key.reveal()+"\x00"+ticket))), nil
}

// CodexLogin runs only from an interactive terminal on the computer owner's side.
func (r *Runner) CodexLogin(ctx context.Context, ticket string, cancel bool) error {
	if !r.real || !r.codexOn || r.app != nil || r.besideOwn() {
		return errors.New("this computer can't run Codex for Workngn")
	}
	if r.in != os.Stdin || r.out != os.Stdout || columns(os.Stdin) == 0 || columns(os.Stdout) == 0 || columns(os.Stderr) == 0 {
		return errors.New("use a terminal without redirection to sign in to Codex")
	}
	id, err := r.loginFor(ticket)
	if err != nil {
		return err
	}
	if cancel {
		return codex.CancelPending(r.codexFolder(), id)
	}
	if err = r.mayUse(api.ToolCodex); err != nil {
		return err
	}
	r.say("Codex will open a browser to sign in with ChatGPT for %s. Anyone allowed to start this ticket could use the reservation. This uses your plan and may use credits. The runner keeps this sign-in in a private folder for this ticket and its reviews. Start within 30 minutes or the reservation expires. It does not use your usual Codex folder.\n", ticket)
	w := openWindow(r.in, r.out)
	if !w.isYes(ctx, "Prepare a sign-in for this ticket?") {
		return w.cancelled(errors.New("sign-in cancelled"))
	}
	if err = r.codex().(codex.Tool).SignIn(ctx, id); err != nil {
		return err
	}
	if after, err := r.loginFor(ticket); err != nil || after != id || r.mayUse(api.ToolCodex) != nil {
		return errors.Join(errors.New("the connection changed while signing in"), codex.CancelPending(r.codexFolder(), id))
	}
	r.say("Ready for %s. Start the ticket in Workngn within 30 minutes.\n", ticket)
	return nil
}

func (r *Runner) clearCodexLogins(all bool) error {
	if !r.real || !r.codexOn {
		return nil
	}
	return codex.ClearPending(r.codexFolder(), all)
}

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
func (r *Runner) codexIDs(ticket string) (id, connection string, err error) {
	if !codexTicket.MatchString(ticket) {
		return "", "", errors.New("give a ticket number such as APP-1")
	}
	c, err := r.store.load()
	if err != nil {
		return "", "", err
	}
	if c == nil || c.Unfinished {
		return "", "", notConnected()
	}
	return c.codexTicketID(ticket), c.codexConnection(), nil
}
func (c saved) codexTicketID(ticket string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Key.reveal()+"\x00"+ticket)))
}
func (c saved) codexConnection() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("codex-profile\x00"+c.Key.reveal())))
}

func (r *Runner) loginFor(ticket string) (string, error) {
	id, _, err := r.codexIDs(ticket)
	return id, err
}

func (r *Runner) codexTerminal() error {
	if !r.real || !r.codexOn || r.app != nil || r.besideOwn() {
		return errors.New("this computer can't run Codex for Workngn")
	}
	if r.in != os.Stdin || r.out != os.Stdout || columns(os.Stdin) == 0 || columns(os.Stdout) == 0 || columns(os.Stderr) == 0 {
		return errors.New("use a terminal without redirection to manage Codex sign-ins")
	}
	return nil
}

// CodexLogin runs only from an interactive terminal on the computer owner's side.
func (r *Runner) CodexLogin(ctx context.Context, ticket string, cancel bool) error {
	if err := r.codexTerminal(); err != nil {
		return err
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

// showApproval is local to the owner. The server still asks before a run.
func (r *Runner) showApproval(ticket, id, connection string) bool {
	until := codex.ApprovalDeadline(r.codexFolder(), id, connection)
	if until.IsZero() || !r.sameCodexConnection(ticket, id, connection) {
		return false
	}
	r.closing(ticket + " has a pending approval until " + until.Local().Format("2 Jan 15:04:05 UTC-07:00") + ". Open the ticket in Workngn. In Backlog, choose Start agent… or set Status to Todo. Review and confirm the run. It must start before the deadline. If it’s still waiting then, approve it again.")
	return true
}

// CodexApprove remembers a private sign-in, but grants access to just one ticket.
func (r *Runner) CodexApprove(ctx context.Context, ticket string) error {
	if err := r.codexTerminal(); err != nil {
		return err
	}
	id, connection, err := r.codexIDs(ticket)
	if err != nil {
		return err
	}
	if err := r.mayUse(api.ToolCodex); err != nil {
		return err
	}
	if r.showApproval(ticket, id, connection) {
		return nil
	}
	r.say("Codex opens a browser for the first ChatGPT sign-in. Workngn remembers it only for this connection, separate from your usual Codex folder. While it stays valid, each new ticket needs only your approval here. Only one run can use this sign-in at a time.\n")
	r.say("Anyone who can start %s within 30 minutes can use this approval. Feedback on that work uses the same sign-in. %s\n", ticket, planRisk)
	r.say("To forget the sign-in, run %s codex-forget. To sign in for just this ticket instead, cancel and run %s codex-sign-in %s.\n", ProgramName(), ProgramName(), ticket)
	w := openWindow(r.in, r.out)
	if !w.isYes(ctx, "Remember the sign-in and approve "+ticket+"?") {
		return w.cancelled(errors.New("approval cancelled"))
	}
	// The terminal and browser may each stay open across a disconnect.
	if !r.sameCodexConnection(ticket, id, connection) {
		return errors.New("the connection changed during approval")
	}
	err = r.codex().(codex.Tool).Approve(ctx, id, connection)
	if err = r.finishCodexApproval(ticket, id, connection, err); err != nil {
		return err
	}
	if !r.showApproval(ticket, id, connection) {
		return errors.New("check the ticket in Workngn. Its approval may already be in use")
	}
	return nil
}

func (r *Runner) sameCodexConnection(ticket, id, connection string) bool {
	after, current, err := r.codexIDs(ticket)
	return err == nil && after == id && current == connection && r.mayUse(api.ToolCodex) == nil
}

func (r *Runner) finishCodexApproval(ticket, id, connection string, err error) error {
	if r.sameCodexConnection(ticket, id, connection) {
		return err
	}
	// An approval can fail after Codex has already created the profile.
	// Leave a new connection's sign-in alone.
	if err == nil {
		err = codex.CancelPending(r.codexFolder(), id)
	}
	return errors.Join(errors.New("the connection changed during approval"), err, codex.ForgetConnection(r.codexFolder(), connection))
}

// CodexForget leaves the owner's usual Codex folder and isolated sign-ins alone.
func (r *Runner) CodexForget(ctx context.Context) error {
	if err := r.codexTerminal(); err != nil {
		return err
	}
	r.say("Forgetting this sign-in prevents future feedback on tickets that use it. Work already in progress continues. Separate ticket sign-ins stay in place.\n")
	w := openWindow(r.in, r.out)
	if !w.isYes(ctx, "Forget the ChatGPT sign-in remembered by Workngn?") {
		return w.cancelled(errors.New("removal cancelled"))
	}
	if err := codex.ForgetProfile(r.codexFolder()); err != nil {
		return err
	}
	return r.reportForgottenCodex()
}

func (r *Runner) reportForgottenCodex() error {
	r.say("Workngn has revoked future use of the remembered sign-in.\n")
	folders, err := codex.RemainingProfiles(r.codexFolder())
	if err != nil {
		return errors.New("couldn't check for remaining Codex folders")
	}
	if len(folders) > 0 {
		r.say("Wait for work in progress to finish. If any of these folders remain after restarting your computer, check them for unsaved sessions. Save any work you need, then manually remove only the folders listed here.\n")
		for _, folder := range folders {
			r.say("  %q\n", folder)
		}
	}
	return nil
}

func (r *Runner) clearCodexLogins(all bool) error {
	if !r.real || !r.codexOn {
		return nil
	}
	err := codex.ClearPending(r.codexFolder(), all)
	if all {
		return errors.Join(err, codex.ForgetProfile(r.codexFolder()))
	}
	return err
}

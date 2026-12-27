package runner

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/codex"
	"workbench/internal/visible"
)

// The app echoes a fresh challenge only for the question the person saw.
// An answer prepared before that question (or by an older app) cannot count.
func codexChallenge() string {
	var b [32]byte
	rand.Read(b[:])
	return fmt.Sprintf("%x", b)
}

func (r *Runner) appCodex(ctx context.Context, command string, words []string) error {
	if !r.real || !r.codexOn || r.besideOwn() || r.app == nil || r.app.challenge == "" {
		return errors.New("this computer can't run Codex for Workngn")
	}
	if err := r.mayUse(api.ToolCodex); err != nil {
		return err
	}
	c, err := r.store.load()
	if err != nil || c == nil || c.Unfinished {
		return notConnected()
	}
	connection := c.codexConnection()
	risks := []string{fmt.Sprintf("Workspace %s on %s.", quoted(c.Workspace), visible.Text(c.Server))}
	var action, ticket string
	switch {
	case command == "codex-approve" && len(words) == 1 && codexTicket.MatchString(words[0]):
		action, ticket = "approve", words[0]
		if r.showApproval(ticket, c.codexTicketID(ticket), connection) {
			return nil
		}
		risks = append(risks,
			"Codex opens your browser the first time. Workngn remembers a separate ChatGPT sign-in for this connection. Only one run can use it at a time.",
			"Anyone who can start "+ticket+" within 30 minutes can use this approval. Feedback uses the same sign-in. Ticket details and relevant files may go to OpenAI.",
			planRisk)
	case command == "codex-forget" && len(words) == 0:
		action = "forget"
		risks = append(risks, "Unused approvals and future feedback using this sign-in will stop working. Work in progress continues. Your personal Codex folder and separate ticket sign-ins stay in place.")
	default:
		return errors.New("check the Codex action and ticket number")
	}
	if !r.askApp(ctx, "codexQuestion", fields{"action": action, "ticket": ticket, "tool": "codex", "name": "Codex", "risks": risks, "challenge": r.app.challenge}) {
		return ending{"refused", "nothing was changed"}
	}
	now, err := r.store.load()
	if err != nil || now == nil || now.Unfinished || now.codexConnection() != connection || now.Server != c.Server || now.Workspace != c.Workspace || r.mayUse(api.ToolCodex) != nil || r.besideOwn() || ctx.Err() != nil {
		return errors.New("the connection changed during confirmation")
	}
	if action == "forget" {
		if codex.ForgetConnection(r.codexFolder(), connection) != nil {
			return errors.New("couldn't forget the Codex sign-in. Try again")
		}
		paths, err := codex.RemainingProfiles(r.codexFolder())
		if err != nil || len(paths) > 0 {
			r.closing("Future use is revoked. After active work ends, run " + ProgramName() + " codex-forget in a terminal to check for remaining private folders.")
		} else {
			r.closing("Workngn has forgotten the Codex sign-in.")
		}
		return nil
	}
	id := c.codexTicketID(ticket)
	signing, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	err = r.codex().(codex.Tool).ApproveFromApp(signing, id, connection)
	if err = r.finishCodexApproval(ticket, id, connection, err); err != nil {
		if errors.Is(signing.Err(), context.DeadlineExceeded) {
			return errors.New("Codex sign-in timed out. Try again")
		}
		return errors.New("couldn't approve this ticket. Check Codex, finish any other run and check for an existing approval")
	}
	if signing.Err() != nil {
		if err := codex.CancelPending(r.codexFolder(), id); err != nil {
			return errors.New("check whether this ticket has already started")
		}
		return signing.Err()
	}
	if !r.showApproval(ticket, id, connection) {
		return errors.New("check the ticket in Workngn. Its approval may already be in use")
	}
	return nil
}

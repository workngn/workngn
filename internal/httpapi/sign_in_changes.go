package httpapi

import (
	"context"
	"net/http"

	"workbench/internal/api"
)

// ChangePassword changes the signed-in person's password. Their other browsers are signed out.
func (s server) ChangePassword(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	var body api.PasswordChange
	if !readJSON(w, r, &body) {
		return
	}
	// It goes on if the browser leaves, but not forever.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), s.patience)
	defer cancel()
	if err := s.accounts.ChangePassword(ctx, sessionCode(r), body.Current, body.Password); err != nil {
		writeProblem(w, err)
		return
	}
	s.events.CheckAll() // whoever was signed out by this hears it at once
	w.WriteHeader(http.StatusNoContent)
}

// GetMyEmail returns the person's address, and the new one that waits for its link.
func (s server) GetMyEmail(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	waiting, err := s.accounts.EmailWaiting(r.Context(), account.ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	answer := api.MyEmail{Email: account.Email}
	if waiting != nil {
		answer.Waiting = &api.WaitingEmail{Email: waiting.Email, ExpiresAt: waiting.ExpiresAt}
	}
	writeJSON(w, http.StatusOK, answer)
}

// ChangeEmail changes the address that the signed-in person signs in with, or sends a link to the new one first.
func (s server) ChangeEmail(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	var body api.EmailChange
	if !readJSON(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), s.patience)
	defer cancel()
	account, waiting, err := s.accounts.ChangeEmail(ctx, sessionCode(r), body.Current, body.Email)
	if err != nil {
		writeProblem(w, err)
		return
	}
	if waiting != nil {
		writeJSON(w, http.StatusAccepted, api.WaitingEmail{Email: waiting.Email, ExpiresAt: waiting.ExpiresAt})
		return
	}
	writeAccount(w, http.StatusOK, account)
}

// SendEmailLinkAgain sends another link to the new address. The one before ends.
func (s server) SendEmailLinkAgain(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), s.patience)
	defer cancel()
	waiting, err := s.accounts.SendEmailLinkAgain(ctx, sessionCode(r))
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, api.WaitingEmail{Email: waiting.Email, ExpiresAt: waiting.ExpiresAt})
}

// GiveUpEmail keeps the person's address and ends the link that was sent to the new one.
func (s server) GiveUpEmail(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	if err := s.accounts.GiveUpEmail(r.Context(), sessionCode(r)); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ConfirmEmail uses up a link. The code comes in the body, because addresses end up in logs.
func (s server) ConfirmEmail(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	var body api.EmailCode
	if !readJSON(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), s.patience)
	defer cancel()
	account, err := s.accounts.ConfirmEmail(ctx, sessionCode(r), body.Code)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeAccount(w, http.StatusOK, account)
}

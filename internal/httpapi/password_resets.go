package httpapi

import (
	"context"
	"errors"
	"net/http"

	"workbench/internal/accounts"
	"workbench/internal/api"
)

// RequestPasswordReset gives everyone the same answer, whether or not the email has an account.
func (s server) RequestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var body api.PasswordResetRequest
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.accounts.RequestReset(r.Context(), body.Email, s.visitor(r)); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// ResetPassword uses up a link. The code comes in the body, because addresses end up in logs.
func (s server) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var body api.NewPassword
	if !readJSON(w, r, &body) {
		return
	}
	// It goes on if the browser leaves, but not forever.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), s.patience)
	defer cancel()
	err := s.accounts.ResetPassword(ctx, body.Code, body.Password)
	// The person's open pages and computers find out that they have lost their access. Also after a
	// problem, because the database may have saved it although its answer was lost. But not after a
	// refusal, or a stranger with made-up links could keep every open page busy.
	var invalid accounts.InvalidError
	if !errors.Is(err, accounts.ErrResetLinkEnded) && !errors.As(err, &invalid) {
		s.events.CheckAll()
	}
	if err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

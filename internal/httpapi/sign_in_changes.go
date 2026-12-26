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

// ChangeEmail changes the address that the signed-in person signs in with.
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
	account, err := s.accounts.ChangeEmail(ctx, sessionCode(r), body.Current, body.Email)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeAccount(w, http.StatusOK, account)
}

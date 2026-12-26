package httpapi

import (
	"net/http"

	"workbench/internal/accounts"
	"workbench/internal/api"
)

// UseOneTimeCode signs in the app that started this server. Other servers don't even read the request.
func (s server) UseOneTimeCode(w http.ResponseWriter, r *http.Request) {
	if !s.accounts.IsHere() {
		writeProblem(w, accounts.ErrNotHere)
		return
	}
	var body api.OneTimeCode
	if !readJSON(w, r, &body) {
		return
	}
	account, code, err := s.accounts.UseOneTimeCode(r.Context(), body.Code)
	if err != nil {
		writeProblem(w, err)
		return
	}
	if s.startSession(w, r, code) {
		writeAccount(w, http.StatusOK, account)
	}
}

// AddPassword lets someone who has only a name sign in elsewhere too.
func (s server) AddPassword(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	var body api.SignInRequest
	if !readJSON(w, r, &body) {
		return
	}
	account, err := s.accounts.AddPassword(r.Context(), sessionCode(r), body.Email, body.Password)
	if err != nil {
		writeProblem(w, err)
		return
	}
	s.events.CheckAll() // whoever was signed out by this hears it at once
	writeAccount(w, http.StatusOK, account)
}

package httpapi

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/workspaces"
)

// GetAccountDeletion says what the person has to know before they delete their account.
func (s server) GetAccountDeletion(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	leaving, err := s.workspaces.Leaving(r.Context(), account.ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.AccountDeletionPlan{OnlyOwner: namedToAPI(leaving.OnlyOwner), Alone: namedToAPI(leaving.Alone)})
}

func namedToAPI(list []workspaces.Named) []api.NamedWorkspace {
	named := []api.NamedWorkspace{} // an empty list, never null
	for _, one := range list {
		named = append(named, api.NamedWorkspace{Id: one.ID, Name: one.Name})
	}
	return named
}

// DeleteAccount deletes the account of the person who is signed in, and signs out all their browsers.
func (s server) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	var body api.AccountDeletion
	if !readJSON(w, r, &body) {
		return
	}
	var password, name string
	if body.Password != nil {
		password = *body.Password
	}
	if body.Name != nil {
		name = *body.Name
	}
	if err := s.accounts.ConfirmPassword(r.Context(), account.ID, password); err != nil {
		writeProblem(w, err)
		return
	}
	// An account that had only a name when its password was checked can get one before StartDeleting looks.
	confirmed := account.Email != ""
	err := s.workspaces.DeletePerson(r.Context(), body.Workspaces, func(tx pgx.Tx) (accounts.Leaver, error) {
		return accounts.StartDeleting(r.Context(), tx, sessionCode(r), name, confirmed)
	})
	if err != nil {
		writeProblem(w, err)
		return
	}
	for _, cookie := range sessionCookies(r) {
		setCookie(w, r, cookie.Name, "", -1)
	}
	w.WriteHeader(http.StatusNoContent)
}

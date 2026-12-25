package httpapi

import (
	"context"
	"net/http"

	"workbench/internal/accounts"
	"workbench/internal/workspaces"
)

type (
	workspaceKey struct{}
	accountKey   struct{}
)

// guardWorkspaces puts the access check in front of every address inside a workspace.
// It goes by the address alone, so a new request there is guarded without anyone remembering to.
func (s server) guardWorkspaces(routes http.Handler) http.Handler {
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account, ok := s.signedIn(w, r)
		if !ok {
			return
		}
		workspace, err := s.workspaces.Access(r.Context(), r.PathValue("workspaceId"), account.ID)
		if err != nil {
			writeProblem(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), workspaceKey{}, workspace)
		ctx = context.WithValue(ctx, accountKey{}, account)
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
	mux := http.NewServeMux()
	mux.Handle("/api/v1/workspaces/{workspaceId}", guarded)
	mux.Handle("/api/v1/workspaces/{workspaceId}/", guarded) // and everything below it
	mux.Handle("/", routes)
	return mux
}

// workspaceOf returns the workspace the check let this person into, with their role.
// If the check never ran, it panics, so the request fails instead of going through.
func workspaceOf(r *http.Request) workspaces.Workspace {
	return r.Context().Value(workspaceKey{}).(workspaces.Workspace)
}

// accountOf returns the person who sent a request inside a workspace. It panics like workspaceOf.
func accountOf(r *http.Request) accounts.Account {
	return r.Context().Value(accountKey{}).(accounts.Account)
}

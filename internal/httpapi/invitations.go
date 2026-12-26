package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/workspaces"
)

// ListInvitations runs after the access check, like everything inside a workspace.
func (s server) ListInvitations(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.workspaces.Invitations(r.Context(), workspaceOf(r))
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.InvitationList{Invitations: []api.Invitation{}} // an empty list, never null
	for _, invitation := range list {
		reply.Invitations = append(reply.Invitations, invitationToAPI(invitation))
	}
	writeJSON(w, http.StatusOK, reply)
}

// CreateInvitation returns the new link's secret code, for the only time.
func (s server) CreateInvitation(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.InvitationRequest
	if r.ContentLength != 0 && !readJSON(w, r, &body) { // a page from before sends nothing
		return
	}
	var welcome string
	if body.Welcome != nil {
		welcome = *body.Welcome
	}
	created, code, err := s.workspaces.Invite(r.Context(), workspaceOf(r), accountOf(r).ID, welcome)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, api.NewInvitation{Invitation: invitationToAPI(created), Code: code})
}

// CancelInvitation makes a link useless.
func (s server) CancelInvitation(w http.ResponseWriter, r *http.Request, _, invitationID string) {
	if err := s.workspaces.CancelInvitation(r.Context(), workspaceOf(r), accountOf(r).ID, invitationID); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// LookUpInvitation says which workspace a link is for, and who made it. People open links before they have an account.
func (s server) LookUpInvitation(w http.ResponseWriter, r *http.Request) {
	var body api.InvitationCode
	if !readJSON(w, r, &body) {
		return
	}
	to, err := s.workspaces.LookUp(r.Context(), body.Code)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.InvitedTo{WorkspaceName: to.WorkspaceName}
	if to.InvitedBy != "" {
		reply.InvitedBy = &to.InvitedBy
	}
	if to.Welcome != "" {
		reply.Welcome = &to.Welcome
	}
	writeJSON(w, http.StatusOK, reply)
}

// AcceptInvitation lets someone who is signed in join.
func (s server) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	var body api.InvitationCode
	if !readJSON(w, r, &body) {
		return
	}
	joined, err := s.workspaces.Join(r.Context(), body.Code, account.ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toAPI(joined))
}

func invitationToAPI(invitation workspaces.Invitation) api.Invitation {
	return api.Invitation{Id: invitation.ID, CreatedBy: invitation.CreatedBy, ExpiresAt: invitation.ExpiresAt}
}

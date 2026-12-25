package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/workspaces"
)

// Everything here runs after the access check, so the person belongs to the workspace.

func (s server) ListMembers(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.workspaces.Members(r.Context(), workspaceOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.MemberList{Members: []api.Person{}} // an empty list, never null
	for _, person := range list {
		reply.Members = append(reply.Members, personToAPI(person))
	}
	writeJSON(w, http.StatusOK, reply)
}

// ChangeRole makes someone an owner or a member.
func (s server) ChangeRole(w http.ResponseWriter, r *http.Request, _, personID string) {
	var body api.NewRole
	if !readJSON(w, r, &body) {
		return
	}
	changed, err := s.workspaces.ChangeRole(r.Context(), workspaceOf(r), accountOf(r).ID, personID, workspaces.Role(body.Role))
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, personToAPI(changed))
}

// RemoveMember ends someone's access. Their live connections notice it by themselves.
func (s server) RemoveMember(w http.ResponseWriter, r *http.Request, _, personID string) {
	if err := s.workspaces.Remove(r.Context(), workspaceOf(r), accountOf(r).ID, personID); err != nil {
		writeProblem(w, err)
		return
	}
	s.sweepFiles(r) // the ones that they didn't send
	w.WriteHeader(http.StatusNoContent)
}

func personToAPI(person workspaces.Person) api.Person {
	return api.Person{Id: person.ID, Name: person.Name, Role: api.Role(person.Role), JoinedAt: person.JoinedAt}
}

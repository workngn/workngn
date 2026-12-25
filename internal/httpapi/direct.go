package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/channels"
)

func (s server) ListConversations(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.channels.ListDirect(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.ConversationList{Conversations: []api.Conversation{}} // never null in the answer
	for _, one := range list {
		reply.Conversations = append(reply.Conversations, conversationToAPI(one))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) StartConversation(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewConversation
	if !readJSON(w, r, &body) {
		return
	}
	started, err := s.channels.StartDirect(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.People)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conversationToAPI(started))
}

func conversationToAPI(one channels.Conversation) api.Conversation {
	reply := api.Conversation{Id: one.ID, People: []api.Author{}, Closed: one.Closed, LastAt: one.LastAt}
	for _, person := range one.People {
		reply.People = append(reply.People, api.Author{Id: person.ID, Name: person.Name})
	}
	return reply
}

package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/channels"
)

// Everything here runs after the access check, so the person belongs to the workspace.

func (s server) ListChannels(w http.ResponseWriter, r *http.Request, _ string) {
	list, err := s.channels.List(r.Context(), workspaceOf(r).ID, accountOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.ChannelList{Channels: []api.Channel{}}
	for _, channel := range list {
		reply.Channels = append(reply.Channels, channelToAPI(channel))
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) CreateChannel(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NewChannel
	if !readJSON(w, r, &body) {
		return
	}
	private, requestID := body.Private != nil && *body.Private, ""
	if body.RequestId != nil {
		requestID = *body.RequestId
	}
	created, err := s.channels.CreateOnce(r.Context(), workspaceOf(r).ID, accountOf(r).ID, requestID, body.Name, private)
	writeChannel(w, http.StatusCreated, created, err)
}

func (s server) RenameChannel(w http.ResponseWriter, r *http.Request, _, channelID string) {
	var body api.ChannelRename
	if !readJSON(w, r, &body) {
		return
	}
	renamed, err := s.channels.RenameFrom(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, body.Name, body.NameFrom)
	writeChannel(w, http.StatusOK, renamed, err)
}

func (s server) JoinChannel(w http.ResponseWriter, r *http.Request, _, channelID string) {
	joined, err := s.channels.Join(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	writeChannel(w, http.StatusOK, joined, err)
}

func (s server) LeaveChannel(w http.ResponseWriter, r *http.Request, _, channelID string) {
	left, err := s.channels.Leave(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	writeChannel(w, http.StatusOK, left, err)
}

func (s server) ChooseChannelNotify(w http.ResponseWriter, r *http.Request, _, channelID string) {
	var body api.ChannelNotify
	if !readJSON(w, r, &body) {
		return
	}
	chosen, err := s.channels.SetNotify(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, channels.Notify(body.Notify))
	writeChannel(w, http.StatusOK, chosen, err)
}

func (s server) ArchiveChannel(w http.ResponseWriter, r *http.Request, _, channelID string) {
	archived, err := s.channels.Archive(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	writeChannel(w, http.StatusOK, archived, err)
}

func (s server) RestoreChannel(w http.ResponseWriter, r *http.Request, _, channelID string) {
	restored, err := s.channels.Restore(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	writeChannel(w, http.StatusOK, restored, err)
}

func (s server) MakeChannelPrivate(w http.ResponseWriter, r *http.Request, _, channelID string) {
	hidden, err := s.channels.MakePrivate(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	writeChannel(w, http.StatusOK, hidden, err)
}

func (s server) ListChannelPeople(w http.ResponseWriter, r *http.Request, _, channelID string) {
	list, err := s.channels.People(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID)
	if err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.ChannelPeople{People: []api.Author{}}
	for _, person := range list {
		reply.People = append(reply.People, api.Author{Id: person.ID, Name: person.Name})
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) AddToChannel(w http.ResponseWriter, r *http.Request, _, channelID, personID string) {
	if err := s.messages.AddPerson(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, personID); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) RemoveFromChannel(w http.ResponseWriter, r *http.Request, _, channelID, personID string) {
	if err := s.channels.RemovePerson(r.Context(), workspaceOf(r).ID, channelID, accountOf(r).ID, personID); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeChannel(w http.ResponseWriter, status int, channel channels.Channel, err error) {
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, status, channelToAPI(channel))
}

func channelToAPI(channel channels.Channel) api.Channel {
	return api.Channel{Id: channel.ID, Name: channel.Name, Joined: channel.Joined, Archived: channel.Archived, General: channel.General, Private: channel.Private, Notify: api.Notify(channel.Notify)}
}

package httpapi

import (
	"net/http"

	"workbench/internal/api"
	"workbench/internal/inbox"
)

func (s server) ListInbox(w http.ResponseWriter, r *http.Request, _ string, params api.ListInboxParams) {
	before := ""
	if params.Before != nil {
		before = *params.Before
	}
	done := params.Done != nil && *params.Done == "true"
	page, err := s.messages.Inbox(r.Context(), workspaceOf(r).ID, accountOf(r).ID, done, before)
	if err != nil {
		writeProblem(w, err)
		return
	}
	var items []*inbox.Item
	for i := range page.Items {
		items = append(items, &page.Items[i].Item)
	}
	if err := s.tickets.WithTitles(r.Context(), workspaceOf(r).ID, accountOf(r).ID, items); err != nil {
		writeProblem(w, err)
		return
	}
	reply := api.InboxPage{Items: []api.InboxItem{}, Earlier: page.Earlier} // the list is never null in the answer
	for _, item := range page.Items {
		one := api.InboxItem{
			Id: item.ID, Kind: item.Kind, CreatedAt: item.CreatedAt,
			ChannelId: unlessEmpty(item.ChannelID), Text: unlessEmpty(item.Text), About: unlessEmpty(item.About),
		}
		if item.Message != nil {
			message := messageToAPI(*item.Message)
			one.Message = &message
		}
		if item.Count > 1 {
			one.Group = &api.InboxGroup{Count: item.Count, Oldest: item.OldestID, Mentions: item.Mentions, First: item.FirstID}
			if item.Mention != nil && item.MentionID != item.ID {
				one.Group.Mention = &api.InboxMention{Id: item.MentionID, Message: messageToAPI(*item.Mention)}
			}
		}
		reply.Items = append(reply.Items, one)
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s server) ClearInbox(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.ClearInbox
	if !readJSON(w, r, &body) {
		return
	}
	moment, err := s.messages.ClearInbox(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.UpTo)
	if err != nil {
		writeProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.InboxCleared{DoneAt: moment})
}

func (s server) UnclearInbox(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.InboxCleared
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.messages.UnclearInbox(r.Context(), workspaceOf(r).ID, accountOf(r).ID, body.DoneAt); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) MarkItemDone(w http.ResponseWriter, r *http.Request, _, itemID string) {
	s.setDone(w, r, itemID, true)
}

func (s server) MarkItemOpen(w http.ResponseWriter, r *http.Request, _, itemID string) {
	s.setDone(w, r, itemID, false)
}

func (s server) setDone(w http.ResponseWriter, r *http.Request, itemID string, done bool) {
	if err := s.messages.SetDone(r.Context(), workspaceOf(r).ID, accountOf(r).ID, itemID, done); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s server) ChooseNotifications(w http.ResponseWriter, r *http.Request, _ string) {
	var body api.NotificationState
	if !readJSON(w, r, &body) {
		return
	}
	chosen := inbox.Notifications{Off: body.Off, PausedUntil: body.PausedUntil, HideText: body.HideText}
	if err := s.messages.SetNotifications(r.Context(), workspaceOf(r).ID, accountOf(r).ID, chosen); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func notificationsToAPI(chosen inbox.Notifications) api.NotificationState {
	return api.NotificationState{Off: chosen.Off, PausedUntil: chosen.PausedUntil, HideText: chosen.HideText}
}

// unlessEmpty leaves an empty text out of the answer.
func unlessEmpty(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

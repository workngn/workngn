package httpapi

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/api"
	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/unread"
)

// LoadOwnState tells the live connections how to read a person's own state: what they haven't
// read yet, and how much is in their inbox. Call it once, when the server starts.
func LoadOwnState(log *events.Log, db *pgxpool.Pool) {
	log.LoadStateWith(func(ctx context.Context, workspaceID, personID string) (any, error) {
		places, err := unread.Load(ctx, db, workspaceID, personID)
		if err != nil {
			return nil, err
		}
		open, mark, err := inbox.Summary(ctx, db, workspaceID, personID)
		if err != nil {
			return nil, err
		}
		chosen, err := inbox.LoadNotifications(ctx, db, workspaceID, personID)
		if err != nil {
			return nil, err
		}
		state := api.PersonState{Notifications: notificationsToAPI(chosen), Unread: []api.UnreadPlace{}, Inbox: api.InboxState{Open: open, Mark: mark}} // the list is never null in the answer
		for _, place := range places {
			one := api.UnreadPlace{ChannelId: place.ChannelID, ReadTo: place.ReadTo, First: place.First, Newest: place.Newest}
			if place.ThreadID != "" {
				one.ThreadId = &place.ThreadID
			}
			if place.Mention != 0 {
				one.Mention = &place.Mention
			}
			state.Unread = append(state.Unread, one)
		}
		return state, nil
	})
}

func (s server) MarkChannelRead(w http.ResponseWriter, r *http.Request, _, channelID string) {
	s.markRead(w, r, channelID, "")
}

func (s server) MarkThreadRead(w http.ResponseWriter, r *http.Request, _, channelID, messageID string) {
	s.markRead(w, r, channelID, messageID)
}

func (s server) markRead(w http.ResponseWriter, r *http.Request, channelID, firstID string) {
	var body api.ReadMark
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.messages.MarkRead(r.Context(), workspaceOf(r).ID, channelID, firstID, accountOf(r).ID, body.UpTo); err != nil {
		writeProblem(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package answers_test

import (
	"testing"

	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

// finds returns the messages that a person finds, by their IDs.
func (w *world) finds(personID string, search messages.Search) map[string]messages.Message {
	w.t.Helper()
	page, err := w.messages.Search(w.t.Context(), w.acme, personID, search)
	w.must(err)
	found := map[string]messages.Message{}
	for _, one := range page.Results {
		if one.Message.ID == "" {
			w.t.Errorf("%+v finds something that is gone", search)
		}
		found[one.Message.ID] = one.Message
	}
	return found
}

// answered lets Ana ask and Claude answer, and returns the answer's ID.
func (w *world) answered() string {
	w.t.Helper()
	sent, question := w.taken()
	w.end(question.ID, good)
	return w.replies(w.ana, sent.ID).Messages[0].ID
}

// Each of these alone would find the answer for somebody who may read it.
func (w *world) waysToFind() map[string]messages.Search {
	return map[string]messages.Search{
		"its words":             {Words: "login.go"},
		"its channel":           {ChannelID: w.room},
		"both":                  {Words: "login.go", ChannelID: w.room},
		"the beginning of both": {Words: "log 41"},
	}
}

func (w *world) wantAnswer(when, personID, id string, want bool) {
	w.t.Helper()
	for way, search := range w.waysToFind() {
		if _, got := w.finds(personID, search)[id]; got != want {
			w.t.Errorf("%s, by %s: found is %v, want %v", when, way, got, want)
		}
	}
}

func TestSearchFindsAnAnswer(t *testing.T) {
	w := newWorld(t)
	id := w.answered()
	w.wantAnswer("Ana, who asked", w.ana, id, true)
	w.wantAnswer("Bo", w.bo, id, true)
	got := w.finds(w.bo, messages.Search{Words: "login.go"})[id]
	if got.Text != good.Text || got.ThreadID == "" || got.Answer == nil || got.Answer.AgentName != "Claude" {
		t.Errorf("%+v %+v", got, got.Answer)
	}

	// Ana didn't write it, although it's kept under her name.
	for _, search := range []messages.Search{{PersonID: w.ana}, {PersonID: w.ana, Words: "login.go"}} {
		if _, there := w.finds(w.ana, search)[id]; there {
			t.Errorf("%+v finds the answer as if Ana had written it", search)
		}
	}
	if len(w.finds(w.ana, messages.Search{PersonID: w.ana})) == 0 {
		t.Error("Ana's own question isn't found any more")
	}

	// An agent's own search stays as it was, also in the channel where it works.
	if len(w.finds(w.ana, messages.Search{Words: "login.go", Scope: &messages.Scope{PrivateID: w.room}})) != 0 {
		t.Error("an agent finds the answer")
	}
	// Other notices, such as that Bo was added, are still not found.
	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.ana, w.cy))
	for _, message := range w.finds(w.ana, messages.Search{ChannelID: w.room}) {
		if message.Notice && message.Answer == nil {
			t.Errorf("a notice is found: %+v", message)
		}
	}
}

func TestSearchHidesAnAnswerFromOthers(t *testing.T) {
	w := newWorld(t)
	id := w.answered()
	other := w.text("INSERT INTO workspaces (name) VALUES ('Other') RETURNING id::text")
	w.wantAnswer("Cy, who isn't in the channel", w.cy, id, false)

	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.bo, w.cy))
	w.wantAnswer("Cy in the channel", w.cy, id, true)
	w.must(w.channels.RemovePerson(t.Context(), w.acme, w.room, w.bo, w.cy))
	w.wantAnswer("Cy, removed from the channel", w.cy, id, false)

	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.bo, w.cy))
	w.must(workspaces.New(w.pool, events.New(w.pool)).Remove(t.Context(), workspaces.Workspace{ID: w.acme}, w.ana, w.cy))
	w.wantAnswer("Cy, removed from the workspace", w.cy, id, false)

	// Whoever asked loses it too, also as an owner of the workspace.
	w.must(w.channels.RemovePerson(t.Context(), w.acme, w.room, w.bo, w.ana))
	w.wantAnswer("Ana, removed from the channel", w.ana, id, false)
	w.wantAnswer("Bo, still there", w.bo, id, true)

	for way, search := range w.waysToFind() {
		page, err := w.messages.Search(t.Context(), other, w.bo, search)
		if err != nil || len(page.Results) != 0 {
			t.Errorf("another workspace, by %s: %+v %v", way, page, err)
		}
	}
	if _, err := w.channels.Archive(t.Context(), w.acme, w.room, w.bo); err != nil {
		t.Fatal(err)
	}
	w.wantAnswer("Bo, in the archived channel", w.bo, id, true)
	w.wantAnswer("Cy, who isn't in the archived channel", w.cy, id, false)
}

func TestSearchForgetsADeletedAnswer(t *testing.T) {
	w := newWorld(t)
	first, second := w.answered(), w.answered()
	w.must(w.messages.Delete(t.Context(), w.acme, w.room, first, w.ana)) // she asked
	w.wantAnswer("deleted by Ana", w.bo, first, false)
	w.wantAnswer("deleted by Ana, for herself", w.ana, first, false)
	w.wantAnswer("the other one", w.bo, second, true)
	w.must(w.messages.Delete(t.Context(), w.acme, w.room, second, w.bo)) // his agent
	w.wantAnswer("deleted by Bo", w.ana, second, false)
}

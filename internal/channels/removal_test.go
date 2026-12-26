package channels

import "testing"

func TestRemovalNotice(t *testing.T) {
	channel := Channel{ID: "private", Name: "plans", Private: true}
	note := removalNotice(channel, "ana", "bo")
	if note == nil || len(note.People) != 1 || note.People[0] != "bo" ||
		note.Text != "You were removed from #plans. Anyone in the channel can add you again." ||
		note.ChannelID != "" || note.MessageID != "" || note.About != "" {
		t.Fatalf("unexpected notice: %+v", note)
	}
	if removalNotice(channel, "bo", "bo") != nil {
		t.Error("Bo left by choice")
	}
	channel.Private = false
	if removalNotice(channel, "ana", "bo") != nil {
		t.Error("Bo can still read the public channel")
	}
}

package messages_test

import "testing"

func TestChannelRemovalNotice(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	ctx := t.Context()
	app := s.channel(t, "plans")
	add := func() { must(t, s.AddPerson(ctx, s.acme, app, s.ana, s.bo)) }
	remove := func(by string) { must(t, s.channels.RemovePerson(ctx, s.acme, app, by, s.bo)) }

	add()
	remove(s.ana)
	s.wantInbox(t, s.bo, "")
	_, err := s.channels.MakePrivate(ctx, s.acme, app, s.ana)
	must(t, err)
	add()
	remove(s.bo)
	s.wantInbox(t, s.bo, "")
	add()
	remove(s.ana)
	remove(s.ana)
	_, err = s.Send(ctx, s.acme, app, s.ana, id(1), "Only for the people still here")
	must(t, err)
	s.wantInbox(t, s.ana, "")
	s.readRemoval(t, "plans")
	s.wantInbox(t, s.bo, "")
}

func (s setup) readRemoval(t *testing.T, channel string) {
	t.Helper()
	page, err := s.Inbox(t.Context(), s.acme, s.bo, false, "")
	must(t, err)
	if len(page.Items) == 0 {
		t.Fatal("missing removal notice")
	}
	item := page.Items[0]
	if item.Kind != "channel_removed" || item.Text != "You were removed from #"+channel+". Anyone in the channel can add you again." ||
		item.ChannelID != "" || item.MessageID != "" || item.Message != nil || item.About != "" {
		t.Fatalf("unexpected removal notice: %+v", item)
	}
	must(t, s.SetDone(t.Context(), s.acme, s.bo, item.ID, true))
}

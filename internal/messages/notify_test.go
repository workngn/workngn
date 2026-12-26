package messages_test

import (
	"errors"
	"testing"

	"workbench/internal/channels"
)

// choose sets what a person hears about from a channel.
func (s setup) choose(t *testing.T, channel, person string, notify channels.Notify) {
	t.Helper()
	got, err := s.channels.SetNotify(t.Context(), s.acme, channel, person, notify)
	if err != nil || got.Notify != notify {
		t.Fatalf("chose %q: %+v %v", notify, got, err)
	}
}

func TestAllMessagesReachTheInbox(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "before")
	s.choose(t, s.general, s.bo, channels.NotifyAll)
	s.send(t, s.ana, 2, "two")
	s.send(t, s.bo, 3, "his own")
	s.send(t, s.ana, 4, "four "+at(s.bo))
	s.reply(t, s.ana, 2, 5, "only in a thread that he doesn't follow")
	if err := s.notice(t, s.ana, s.general, "", "a notice"); err != nil {
		t.Fatal(err)
	}
	s.wantInbox(t, s.bo, "mention 4, message 2")
	s.wantInbox(t, s.ana, "")

	// Without the mention, it's still a message of the channel.
	s.edit(t, s.ana, 4, "four")
	s.wantInbox(t, s.bo, "message 4, message 2")
	s.edit(t, s.ana, 2, "two "+atChannel)
	s.wantInbox(t, s.bo, "mention 2, message 4")

	// Something quieter leaves what is there, until he reads it. Mentions wait for "done".
	s.choose(t, s.general, s.bo, channels.NotifyMuted)
	last := s.send(t, s.ana, 6, "six")
	s.wantInbox(t, s.bo, "mention 2, message 4")
	s.read(t, s.bo, s.general, "", last.Number)
	s.wantInbox(t, s.bo, "mention 2")
}

func TestAMutedChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.choose(t, s.general, s.bo, channels.NotifyMuted)
	s.send(t, s.ana, 1, "one")
	sent := s.send(t, s.ana, 2, atChannel)
	s.wantInbox(t, s.bo, "")
	if len(sent.Unreached) != 0 {
		t.Error("the writer learns that someone muted the channel")
	}
	s.send(t, s.ana, 3, atChannel+at(s.bo))
	s.wantInbox(t, s.bo, "mention 3")
	s.reply(t, s.ana, 3, 4, "he follows this thread, because it names him")
	s.wantInbox(t, s.bo, "reply 4 x2")
}

func TestWhoMayChoose(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app") // only Ana is in it
	talk := s.direct(t, s.ana, s.bo).general
	try := func(channel, person string, notify channels.Notify, want error) {
		t.Helper()
		if _, err := s.channels.SetNotify(t.Context(), s.acme, channel, person, notify); !errors.Is(err, want) {
			t.Errorf("err=%v, want %v", err, want)
		}
	}
	try(app, s.bo, channels.NotifyMuted, channels.ErrNotJoined)
	hidden, err := s.channels.CreatePrivate(t.Context(), s.acme, s.ana, "secret")
	must(t, err)
	try(hidden.ID, s.bo, channels.NotifyMuted, channels.ErrNotFound)
	try(talk, s.bo, channels.NotifyMuted, channels.ErrDirect)
	try(s.general, s.bo, "loud", channels.ErrInvalidNotify)

	// It's Bo's own choice, only his pages hear of it, and leaving forgets it.
	if _, err := s.channels.Join(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	mute := func() error {
		_, err := s.channels.SetNotify(t.Context(), s.acme, app, s.bo, channels.NotifyMuted)
		return err
	}
	must(t, mute())
	notifyOf := func(person string) channels.Notify {
		t.Helper()
		list, err := s.channels.List(t.Context(), s.acme, person)
		if err != nil {
			t.Fatal(err)
		}
		for _, channel := range list {
			if channel.ID == app {
				return channel.Notify
			}
		}
		return ""
	}
	if ana, bo := notifyOf(s.ana), notifyOf(s.bo); ana != channels.NotifyMentions || bo != channels.NotifyMuted {
		t.Errorf("ana %q, bo %q", ana, bo)
	}
	left, err1 := s.channels.Leave(t.Context(), s.acme, app, s.bo)
	_, err2 := s.channels.Join(t.Context(), s.acme, app, s.bo)
	must(t, errors.Join(err1, err2))
	if left.Notify != channels.NotifyMentions || notifyOf(s.bo) != channels.NotifyMentions {
		t.Errorf("after leaving %q, and after joining again %q", left.Notify, notifyOf(s.bo))
	}
}

func TestRemovingANameLeavesOnlyTheChannelMention(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.choose(t, s.general, s.bo, channels.NotifyMuted)
	s.send(t, s.ana, 1, at(s.bo)+" "+atChannel)
	s.wantInbox(t, s.bo, "mention 1")
	s.edit(t, s.ana, 1, atChannel)
	s.wantInbox(t, s.bo, "")
}

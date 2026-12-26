package messages_test

import (
	"testing"

	"workbench/internal/dbtest"
	"workbench/internal/events"
)

func TestConcurrentJoinAndAdd(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	channel := s.channel(t, "app")
	before := dbtest.Changes(t, s.pool, "channels_changed", channel)
	answers := dbtest.Together(t, s.pool, func(i int) error {
		if i == 0 {
			return s.AddPerson(t.Context(), s.acme, channel, s.ana, s.bo)
		}
		joined, err := s.channels.Join(t.Context(), s.acme, channel, s.bo)
		if !joined.Joined {
			t.Error("Bo did not join")
		}
		return err
	})
	if answers != [2]error{} {
		t.Fatal(answers)
	}
	people, err := s.channels.People(t.Context(), s.acme, channel, s.bo)
	if err != nil || len(people) != 2 || people[0].ID != s.ana || people[1].ID != s.bo {
		t.Errorf("people %+v, %v", people, err)
	}
	if n := dbtest.Changes(t, s.pool, "channels_changed", channel) - before; n != 1 {
		t.Errorf("%d channel updates", n)
	}
}

func TestConcurrentReplies(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "Lunch")
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	people := [2]string{s.ana, s.bo}
	texts := [2]string{"Noon", "One"}
	answers := dbtest.Together(t, s.pool, func(i int) error {
		got, err := s.SendReply(t.Context(), s.acme, s.general, people[i], id(1), id(i+2), texts[i], false)
		if got.ID != id(i+2) || got.ThreadID != id(1) || got.Text != texts[i] {
			t.Errorf("reply %d: %+v", i, got)
		}
		return err
	})
	if answers != [2]error{} {
		t.Fatal(answers)
	}
	thread := s.thread(t, 1, 0)
	news, err := s.log.After(t.Context(), s.acme, before)
	if thread.First.ReplyCount != 2 || len(thread.Messages) != 2 || err != nil || len(news) != 4 {
		t.Fatalf("thread %+v, events %+v, %v", thread, news, err)
	}
	first := 0
	if thread.Messages[0].ID == id(3) {
		first = 1
	}
	for j, i := range []int{first, 1 - first} {
		reply := thread.Messages[j]
		sent, changed := news[2*j], news[2*j+1]
		if reply.ID != id(i+2) || reply.Text != texts[i] || sent.Kind != events.MessageSent || sent.MessageID != reply.ID || changed.Kind != events.MessageChanged || changed.MessageID != id(1) {
			t.Errorf("reply %+v, events %+v %+v", reply, sent, changed)
		}
	}
}

func TestConcurrentReactions(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "Lunch")
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	answers := dbtest.Together(t, s.pool, func(i int) error {
		return s.React(t.Context(), s.acme, s.general, id(1), []string{s.ana, s.bo}[i], "👍", true)
	})
	if answers != [2]error{} {
		t.Fatal(answers)
	}
	if got := reactions(s.list(t, 0).Messages[0]); got != "👍 ana bo" && got != "👍 bo ana" {
		t.Errorf("reactions: %q", got)
	}
	news, err := s.log.After(t.Context(), s.acme, before)
	if err != nil || len(news) != 2 {
		t.Fatalf("events %+v, %v", news, err)
	}
	for _, event := range news {
		if event.Kind != events.MessageChanged || event.MessageID != id(1) {
			t.Errorf("event %+v", event)
		}
	}
}

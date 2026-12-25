package channels_test

import (
	"errors"
	"testing"

	"workbench/internal/channels"
	"workbench/internal/events"
)

func TestNamesOfPrivateChannels(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	var hidden channels.Channel
	for range 2 { // two private ones, and the public one, all with the same name
		var err error
		if hidden, err = s.CreatePrivate(t.Context(), s.acme, s.ana, " #App"); err != nil || hidden.Name != "app" || !hidden.Private || !hidden.Joined {
			t.Fatalf("%+v %v", hidden, err)
		}
	}
	if list := s.list(t, s.ana); len(list) != 4 {
		t.Errorf("Ana sees %+v", list)
	}
	if list := s.list(t, s.bo); len(list) != 2 || list[0].ID != app || list[0].Private {
		t.Errorf("Bo sees %+v", list)
	}
	// Everyone knows that #general exists, and joining a workspace finds it by its name.
	if _, err := s.CreatePrivate(t.Context(), s.acme, s.ana, "general"); !errors.Is(err, channels.ErrNameTaken) {
		t.Errorf("create general: %v", err)
	}
	if _, err := s.Rename(t.Context(), s.acme, hidden.ID, s.ana, "general"); !errors.Is(err, channels.ErrNameTaken) {
		t.Errorf("rename to general: %v", err)
	}
	// A public channel gives its name back when it becomes private.
	if _, err := s.MakePrivate(t.Context(), s.acme, app, s.ana); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(t.Context(), s.acme, s.bo, "app"); err != nil {
		t.Errorf("the name should be free: %v", err)
	}
}

func TestWhoMayChangeWhoIsInAChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	general, app := s.list(t, s.ana)[0].ID, s.create(t, "app")
	try := func(channel, person, other string, want error) {
		t.Helper()
		if err := s.RemovePerson(t.Context(), s.acme, channel, person, other); !errors.Is(err, want) {
			t.Errorf("err=%v, want %v", err, want)
		}
	}
	try(general, s.ana, s.bo, channels.ErrGeneral)
	try(app, s.bo, s.ana, channels.ErrNotJoined) // he sees it, but isn't in it
	try(app, s.ana, s.bo, nil)                   // he isn't there anyway
	try(app, s.ana, "not an ID", nil)
	if _, err := s.Join(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	if people, err := s.People(t.Context(), s.acme, app, s.bo); err != nil || len(people) != 2 || people[0] != (channels.Person{ID: s.ana, Name: "ana"}) || people[1].Name != "bo" {
		t.Errorf("%+v %v", people, err)
	}
	try(app, s.bo, s.ana, nil)
	try(app, s.bo, s.bo, nil) // the last one may leave a public channel
	if people, err := s.People(t.Context(), s.acme, app, s.bo); err != nil || len(people) != 0 {
		t.Errorf("%+v %v", people, err)
	}
	if _, err := s.People(t.Context(), s.other, app, s.cy); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("from another workspace: %v", err)
	}
}

// Like renaming: first restore it.
func TestAnArchivedChannelStaysAsItIs(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	if _, err := s.Archive(t.Context(), s.acme, app, s.ana); err != nil {
		t.Fatal(err)
	}
	_, renamed := s.Rename(t.Context(), s.acme, app, s.ana, "new")
	_, hidden := s.MakePrivate(t.Context(), s.acme, app, s.ana)
	if !errors.Is(renamed, channels.ErrArchived) || !errors.Is(hidden, channels.ErrArchived) {
		t.Errorf("rename: %v, make private: %v", renamed, hidden)
	}
	if list := s.list(t, s.ana); list[0].Private || list[0].Name != "app" {
		t.Errorf("%+v", list)
	}
}

// Only the person who lost a private channel hears about that, and only in a way that doesn't name it.
func TestWhatIsRecordedAboutPrivateChannels(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.create(t, "app")
	if _, err := s.Join(t.Context(), s.acme, app, s.bo); err != nil {
		t.Fatal(err)
	}
	before, err := s.log.Last(t.Context(), s.acme)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time, nothing changes
		if hidden, err := s.MakePrivate(t.Context(), s.acme, app, s.ana); err != nil || !hidden.Private {
			t.Fatalf("%+v %v", hidden, err)
		}
	}
	for range 2 {
		if err := s.RemovePerson(t.Context(), s.acme, app, s.ana, s.bo); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.log.After(t.Context(), s.acme, before)
	want := []events.Event{
		{Number: before + 1, Kind: events.ChannelsChanged}, // it was public, so this isn't a secret
		{Number: before + 2, Kind: events.ChannelsChanged, ChannelID: app},
		{Number: before + 3, Kind: events.ChannelsChanged, PersonID: s.bo},
		{Number: before + 4, Kind: events.ChannelsChanged, ChannelID: app},
	}
	if err != nil || len(list) != len(want) {
		t.Fatalf("%+v %v", list, err)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("%+v, want %+v", list[i], want[i])
		}
	}
}

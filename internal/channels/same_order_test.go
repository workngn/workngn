package channels_test

import "testing"

func TestListReturnsAllVisibleNamesForLocalSorting(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	want := map[string]string{s.list(t, s.ana)[0].ID: "general"}
	for _, name := range []string{"release-10", "release-2", "école", "zebra", "مدرسة"} {
		want[s.create(t, name)] = name
	}
	private, err := s.CreatePrivate(t.Context(), s.acme, s.ana, "école")
	if err != nil {
		t.Fatal(err)
	}
	want[private.ID] = "école"
	for _, channel := range s.list(t, s.ana) {
		if want[channel.ID] != channel.Name {
			t.Errorf("unexpected channel %s %q", channel.ID, channel.Name)
		}
		delete(want, channel.ID)
	}
	if len(want) != 0 {
		t.Errorf("missing channels: %v", want)
	}
}

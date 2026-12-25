package computers

import (
	"context"
	"errors"
	"testing"
)

// The key was fine a moment ago. But before the computer is online, it is disconnected. Its
// connection may not hear about that any more, so coming online must look again.
func TestDisconnectedWhileComingOnline(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(ctx context.Context, w *world, computer Known) error{
		"disconnected": func(ctx context.Context, w *world, computer Known) error {
			return w.service.Disconnect(ctx, w.acme, w.ana.ID, computer.ID)
		},
		"password reset": func(ctx context.Context, w *world, _ Known) error {
			return w.people.ResetPassword(ctx, w.resetLink(t), newPassword)
		},
	} {
		w := newWorld(t)
		key, code := w.start(t)
		w.mustClaim(t, w.ana, code)
		if err := <-w.accept(t, key); err != nil {
			t.Fatal(err)
		}
		computer, err := w.service.Find(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		if err := end(t.Context(), w, computer); err != nil {
			t.Fatal(err)
		}
		if _, err := w.service.GoOnline(t.Context(), computer, laptop); !errors.Is(err, ErrDisconnected) {
			t.Errorf("%s: it came online: %v", name, err)
		}
		if len(w.service.open) != 0 {
			t.Errorf("%s: it keeps its place", name)
		}
	}
}

// A removal disconnects the person's computers. If that ever goes wrong, their keys still don't work.
func TestAKeyNeedsAMember(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.bo, code)
	if err := <-w.accept(t, key); err != nil {
		t.Fatal(err)
	}
	computer, err := w.service.Find(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := w.service.GoOnline(t.Context(), computer, laptop)
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, "UPDATE members SET removed_at = now() WHERE user_id = $1", w.bo.ID)
	if _, err := connection.Check(t.Context()); !errors.Is(err, ErrDisconnected) {
		t.Errorf("staying online: %v", err)
	}
	if _, err := w.service.Find(t.Context(), key); !errors.Is(err, ErrDisconnected) {
		t.Errorf("connecting: %v", err)
	}
	if _, err := w.service.GoOnline(t.Context(), computer, laptop); !errors.Is(err, ErrDisconnected) {
		t.Errorf("coming online: %v", err)
	}
}

// When a newer connection took over, the older one's end is no news for the open pages.
func TestOnlyTheNewestConnectionGoesOffline(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	if err := <-w.accept(t, key); err != nil {
		t.Fatal(err)
	}
	computer, err := w.service.Find(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	var both []*Connection
	for range 2 {
		connection, err := w.service.GoOnline(t.Context(), computer, laptop)
		if err != nil {
			t.Fatal(err)
		}
		both = append(both, connection)
	}
	before, _ := w.log.Last(t.Context(), w.acme)
	for i, connection := range both {
		if err := connection.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if last, err := w.log.Last(t.Context(), w.acme); err != nil || last != before+int64(i) {
			t.Errorf("after closing number %d: %d changes, %v", i+1, last-before, err)
		}
	}
}

// A new connection took the place of the older one, which therefore says nothing when it ends. Then
// the new one can't be saved. It has to say that the computer is offline.
func TestAConnectionThatFailsGoesOfflineToo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	key, code := w.start(t)
	w.mustClaim(t, w.ana, code)
	if err := <-w.accept(t, key); err != nil {
		t.Fatal(err)
	}
	computer, err := w.service.Find(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	older, err := w.service.GoOnline(t.Context(), computer, laptop)
	if err != nil {
		t.Fatal(err)
	}
	ended, end := context.WithCancel(t.Context())
	end()
	newer, err := w.service.GoOnline(ended, computer, laptop)
	if err == nil || newer == nil {
		t.Fatalf("%v, and the connection to close: %v", err, newer)
	}
	if err := older.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	before, _ := w.log.Last(t.Context(), w.acme)
	if err := newer.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if last, err := w.log.Last(t.Context(), w.acme); err != nil || last != before+1 {
		t.Errorf("%d changes, %v", last-before, err)
	}
}

package events_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
)

const channel = "00000000-0000-4000-8000-000000000001"

func TestChangesAreNumberedWithoutGaps(t *testing.T) {
	t.Parallel()
	log, _, acme, other := setUp(t)
	for range 3 {
		save(t, log, acme)
	}
	save(t, log, other)
	refused := errors.New("refused")
	err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged})
		return errors.Join(err, refused)
	})
	if !errors.Is(err, refused) {
		t.Fatal(err)
	}
	save(t, log, acme)

	list, err := log.After(t.Context(), acme, 1)
	if err != nil || len(list) != 3 || list[0].Number != 2 || list[2].Number != 4 || list[0].ChannelID != channel || list[0].MessageID != "" || list[0].Kind != events.ChannelsChanged {
		t.Fatalf("%+v %v", list, err)
	}
	if last, err := log.Last(t.Context(), acme); err != nil || last != 4 {
		t.Errorf("last=%d err=%v", last, err)
	}
	if list, err := log.After(t.Context(), acme, 4); err != nil || len(list) != 0 {
		t.Errorf("nothing is new: %+v %v", list, err)
	}
}

func TestALongAbsenceComesInParts(t *testing.T) {
	t.Parallel()
	log, _, acme, _ := setUp(t)
	err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		for range 450 {
			if _, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	seen, parts := int64(0), 0
	for {
		list, err := log.After(t.Context(), acme, seen)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 0 {
			break
		}
		if list[0].Number != seen+1 {
			t.Fatalf("got %d after %d", list[0].Number, seen)
		}
		seen, parts = list[len(list)-1].Number, parts+1
	}
	if seen != 450 || parts < 2 {
		t.Errorf("seen=%d in %d parts", seen, parts)
	}
}

func TestMissingChangesAreNeverHidden(t *testing.T) {
	t.Parallel()
	log, pool, acme, _ := setUp(t)
	for range 5 {
		save(t, log, acme)
	}
	// Number 3 is old, although 2 isn't: the clock may differ a little from the order.
	if _, err := pool.Exec(t.Context(), "UPDATE events SET created_at = now() - interval '8 days' WHERE number IN (1, 3)"); err != nil {
		t.Fatal(err)
	}
	if err := log.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	for after, gap := range map[int64]bool{0: true, 1: true, 2: true, 3: false, 4: false, 5: false, 6: true} {
		if _, err := log.After(t.Context(), acme, after); errors.Is(err, events.ErrGap) != gap || (err != nil && !gap) {
			t.Errorf("after %d: err=%v, want a gap: %v", after, err, gap)
		}
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM events"); err != nil {
		t.Fatal(err)
	}
	if _, err := log.After(t.Context(), acme, 4); !errors.Is(err, events.ErrGap) {
		t.Errorf("everything was cleaned up: err=%v", err)
	}
}

// Saving is the last step, and it may fail after the database did it. So everyone looks then too. But
// a change that was refused before has changed nothing.
func TestSignalsWhenSavingFails(t *testing.T) {
	t.Parallel()
	log, pool, acme, _ := setUp(t)
	signals, done := log.Subscribe(acme)
	defer done()
	refused := errors.New("refused")
	if err := log.Save(t.Context(), acme, func(pgx.Tx) error { return refused }); !errors.Is(err, refused) || len(signals) != 0 {
		t.Errorf("refused: %v, %d signals", err, len(signals))
	}
	record := func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged})
		return err
	}
	// Someone who leaves during the last step doesn't stop it.
	ctx, leave := context.WithCancel(t.Context())
	err := log.Save(ctx, acme, func(tx pgx.Tx) error {
		defer leave()
		return record(tx)
	})
	if last, _ := log.Last(t.Context(), acme); err != nil || last != 1 || len(signals) != 1 {
		t.Errorf("left: %v, number %d, %d signals", err, last, len(signals))
	}
	for len(signals) > 0 {
		<-signals
	}
	if _, err := pool.Exec(t.Context(), `
		CREATE FUNCTION fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'the last step fails'; END $$;
		CREATE CONSTRAINT TRIGGER fail AFTER INSERT ON events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail()`); err != nil {
		t.Fatal(err)
	}
	own, doneOwn := log.SubscribeState(acme, "bo")
	defer doneOwn()
	<-own // it starts with one, to load the state
	err = log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		return errors.Join(record(tx), events.StateChanged(tx, "bo"))
	})
	if err == nil || len(signals) != 1 || len(own) != 1 {
		t.Errorf("failed: %v, %d signals, %d for Bo's own state", err, len(signals), len(own))
	}
}

// Without a limit, a database that hangs would keep the request and its connection forever.
func TestTheLastStepHasALimit(t *testing.T) {
	t.Parallel()
	log, pool, acme, _ := setUp(t)
	log.LimitLastStep(200 * time.Millisecond)
	if _, err := pool.Exec(t.Context(), `
		CREATE FUNCTION hang() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(8); RETURN NULL; END $$;
		CREATE CONSTRAINT TRIGGER hang AFTER INSERT ON events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION hang()`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged})
		return err
	})
	if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took > 5*time.Second {
		t.Errorf("%v after %v", err, took)
	}
}

func TestSignals(t *testing.T) {
	t.Parallel()
	log, _, acme, other := setUp(t)
	first, stopFirst := log.Subscribe(acme)
	second, stopSecond := log.Subscribe(acme)
	elsewhere, stopElsewhere := log.Subscribe(other)
	defer stopFirst()
	defer stopElsewhere()

	inside := false
	err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged})
		inside = len(first) > 0
		return err
	})
	if err != nil || inside {
		t.Fatalf("err=%v, signalled before it was saved: %v", err, inside)
	}
	save(t, log, acme) // nobody listens yet, and this must not wait for them
	if len(first) != 1 || len(second) != 1 || len(elsewhere) != 0 {
		t.Fatalf("signals: %d %d, in another workspace %d", len(first), len(second), len(elsewhere))
	}
	<-first
	<-second
	stopSecond()
	save(t, log, acme)
	if len(first) != 1 || len(second) != 0 {
		t.Errorf("after one stopped: %d %d", len(first), len(second))
	}
	<-first

	log.Stop()
	log.Stop() // twice is fine
	if _, open := <-first; open {
		t.Error("stopping must end every subscription")
	}
	late, stopLate := log.Subscribe(acme)
	defer stopLate()
	if _, open := <-late; open {
		t.Error("a subscription after stopping must end at once")
	}
	save(t, log, acme) // the last requests still finish
}

func TestOwnStateSignals(t *testing.T) {
	t.Parallel()
	log, _, acme, other := setUp(t)
	first, stopFirst := log.SubscribeState(acme, "bo")
	second, stopSecond := log.SubscribeState(acme, "bo")
	ana, stopAna := log.SubscribeState(acme, "ana")
	elsewhere, stopElsewhere := log.SubscribeState(other, "bo")
	everyone, stopEveryone := log.Subscribe(acme)
	defer stopFirst()
	defer stopAna()
	defer stopElsewhere()
	defer stopEveryone()
	want := func(when string, counts ...int) {
		t.Helper()
		for i, signals := range []<-chan struct{}{first, second, ana, elsewhere, everyone} {
			if len(signals) != counts[i] {
				t.Errorf("%s: subscription %d has %d signals, want %d", when, i, len(signals), counts[i])
			}
			for len(signals) > 0 {
				<-signals
			}
		}
	}
	change := func(result error, people ...string) {
		t.Helper()
		err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
			for _, person := range people {
				if err := events.StateChanged(tx, person); err != nil {
					return err
				}
			}
			if len(first) > 0 {
				t.Error("signalled before it was saved")
			}
			return result
		})
		if !errors.Is(err, result) {
			t.Fatal(err)
		}
	}

	want("at first, to send the current state", 1, 1, 1, 1, 0)
	change(nil, "bo")
	want("Bo's state changed", 1, 1, 0, 0, 0)
	change(nil, "bo", "ana")
	want("both changed", 1, 1, 1, 0, 0)
	change(errors.New("refused"), "bo")
	want("nothing was saved", 0, 0, 0, 0, 0)
	change(nil)
	want("nothing changed", 0, 0, 0, 0, 0)
	save(t, log, acme)
	log.CheckAll()
	want("only numbered changes", 0, 0, 0, 0, 1)
	err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged})
		return errors.Join(err, events.StateChanged(tx, "bo"))
	})
	if err != nil {
		t.Fatal(err)
	}
	want("a numbered change and Bo's state", 1, 1, 0, 0, 1)
	stopSecond()
	change(nil, "bo")
	want("after one stopped", 1, 0, 0, 0, 0)

	if last, err := log.Last(t.Context(), acme); err != nil || last != 2 {
		t.Errorf("last=%d err=%v, but a person's own state must not take a number", last, err)
	}
	want("everything was looked at", 0, 0, 0, 0, 0)
	log.Stop()
	select {
	case <-first: // closed
	default:
		t.Error("stopping must end every subscription")
	}
}

// A step inside a change can be undone alone. Only what is really saved is announced.
func TestSignalsFromNestedSteps(t *testing.T) {
	t.Parallel()
	log, _, acme, _ := setUp(t)
	everyone, stopEveryone := log.Subscribe(acme)
	defer stopEveryone()
	bo, stopBo := log.SubscribeState(acme, "bo")
	defer stopBo()
	ana, stopAna := log.SubscribeState(acme, "ana")
	defer stopAna()
	<-bo
	<-ana
	undone := errors.New("undone")
	step := func(tx pgx.Tx, person string, result error) error {
		err := pgx.BeginFunc(t.Context(), tx, func(tx pgx.Tx) error {
			return pgx.BeginFunc(t.Context(), tx, func(tx pgx.Tx) error { // two levels deep
				_, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged})
				return errors.Join(err, events.StateChanged(tx, person), result)
			})
		})
		if errors.Is(err, undone) {
			return nil
		}
		return err
	}
	for _, tt := range []struct {
		result        error
		everyone, bos int
	}{{nil, 1, 1}, {undone, 0, 0}} {
		err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
			return errors.Join(events.StateChanged(tx, "ana"), step(tx, "bo", tt.result))
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(everyone) != tt.everyone || len(bo) != tt.bos || len(ana) != 1 {
			t.Errorf("step ends with %v: everyone=%d bo=%d ana=%d", tt.result, len(everyone), len(bo), len(ana))
		}
		for _, signals := range []<-chan struct{}{everyone, bo, ana} {
			for len(signals) > 0 {
				<-signals
			}
		}
	}
}

func TestANestedStepKeepsWhatCameBefore(t *testing.T) {
	t.Parallel()
	log, _, acme, _ := setUp(t)
	everyone, stopEveryone := log.Subscribe(acme)
	defer stopEveryone()
	err := log.Save(t.Context(), acme, func(tx pgx.Tx) error {
		if _, err := events.Record(t.Context(), tx, acme, events.Event{Kind: events.ChannelsChanged}); err != nil {
			return err
		}
		return pgx.BeginFunc(t.Context(), tx, func(tx pgx.Tx) error { return events.StateChanged(tx, "bo") })
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(everyone) != 1 {
		t.Error("the number from before the step wasn't announced")
	}
}

// Stopping isn't a failure of the loader, so it must not look like one in the log.
func TestStoppingEndsALoadQuietly(t *testing.T) {
	t.Parallel()
	log := events.New(nil)
	log.LoadStateWith(func(ctx context.Context, _, _ string) (any, error) {
		log.Stop()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	log.LoadPlaces() <- struct{}{}
	if state, err := log.State(t.Context(), "acme", "bo"); state != nil || err != nil {
		t.Errorf("%s %v", state, err)
	}
}

// A change outside of Save would never be announced, so it must not go unnoticed.
func TestOwnStateChangesOnlyInsideSave(t *testing.T) {
	t.Parallel()
	_, pool, _, _ := setUp(t)
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return events.StateChanged(tx, "bo") })
	if err == nil {
		t.Error("it was accepted")
	}
}

func TestWaitingForTheLastConnections(t *testing.T) {
	t.Parallel()
	synctest.Test(t, checkWaitingForTheLastConnections)
}

func checkWaitingForTheLastConnections(t *testing.T) {
	log := events.New(nil)
	_, first := log.Subscribe("acme")
	_, second := log.SubscribeState("other", "bo")
	log.Stop()
	_, late := log.Subscribe("acme") // it still has to say goodbye
	soon, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	first()
	second()
	if err := log.Wait(soon); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("one is still open: %v", err)
	}
	late()
	if err := log.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func setUp(t *testing.T) (log *events.Log, pool *pgxpool.Pool, acme, other string) {
	t.Helper()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for name, id := range map[string]*string{"Acme": &acme, "Other": &other} {
		if err := pool.QueryRow(t.Context(), "INSERT INTO workspaces (name) VALUES ($1) RETURNING id::text", name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	return events.New(pool), pool, acme, other
}

func save(t *testing.T, log *events.Log, workspace string) {
	t.Helper()
	err := log.Save(t.Context(), workspace, func(tx pgx.Tx) error {
		_, err := events.Record(t.Context(), tx, workspace, events.Event{Kind: events.ChannelsChanged, ChannelID: channel})
		return err
	})
	if err != nil {
		t.Fatal(fmt.Errorf("save: %w", err))
	}
}

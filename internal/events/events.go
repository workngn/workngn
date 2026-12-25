// Package events numbers every change in a workspace, and tells open pages to look for new ones.
// A page that was away asks for the changes after the last number it saw.
//
// A person's own state, such as what they have read, works differently. It has no numbers. The
// person's open pages get all of it again after each change, and nobody else hears about it.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Kind says what changed.
type Kind string

const (
	MessageSent      Kind = "message_sent"
	MessageChanged   Kind = "message_changed"
	MessageDeleted   Kind = "message_deleted"
	ChannelsChanged  Kind = "channels_changed"
	ProjectsChanged  Kind = "projects_changed" // its channel is the home of the project
	TicketsChanged   Kind = "tickets_changed"  // the same for a ticket in the project
	WorkspaceChanged Kind = "workspace_changed"
	MembersChanged   Kind = "members_changed" // someone joined, was removed or got another role
	AIChanged        Kind = "ai_changed"      // an AI service, or what it is used for, changed
	ComputersChanged Kind = "computers_changed"
	AgentsChanged    Kind = "agents_changed"
	SkillsChanged    Kind = "skills_changed"
	ToolsChanged     Kind = "connected_tools_changed" // a tool that owners connected, or what it may do
)

// pageSize is how many events are read at once.
const pageSize = 200

// loadLimit is how long loading a person's own state may take. Their other updates wait for it.
const loadLimit = 2 * time.Second

// ErrGap means that some changes after a number are no longer stored. The page must load everything again.
var ErrGap = errors.New("some of the changes are no longer stored")

// Event is one change. It never holds text, only where to find what changed.
type Event struct {
	Number               int64
	Kind                 Kind
	ChannelID, MessageID string // empty if the change isn't about one
	PersonID             string // the only person who hears about it, or empty for everyone. With a channel, they were added to it
}

// Log keeps the changes. Create it with New. All parts of the server must share one,
// because its signals only reach the pages connected to this program.
type Log struct {
	db      *pgxpool.Pool
	mu      sync.Mutex                        // guards the fields below
	waiting map[string]map[chan struct{}]bool // by workspace, for numbered changes
	owners  map[owner]map[chan struct{}]bool  // by workspace and person, for their own state
	load    StateLoader                       // nil if nobody has any state
	stopped bool
	open    sync.WaitGroup // subscriptions that aren't done

	running context.Context // ends when the server stops
	stop    context.CancelFunc
	places  chan struct{} // holds one value for each load that is running

	lastStep time.Duration // how long the last step of saving may take
}

// owner is the person whose own state it is, in one workspace.
type owner struct{ workspaceID, personID string }

// StateLoader reads all of a person's own state in a workspace. The result is sent as JSON. For nil,
// nothing is sent and the page keeps what it has, so "nothing unread" needs a value of its own.
// It must return when ctx ends, which is after 2 seconds, or sooner if the server stops.
type StateLoader func(ctx context.Context, workspaceID, personID string) (state any, err error)

func New(db *pgxpool.Pool) *Log {
	running, stop := context.WithCancel(context.Background())
	places := 1
	if db != nil { // some tests have none
		places = max(1, int(db.Config().MaxConns)/2)
	}
	return &Log{
		db: db, waiting: map[string]map[chan struct{}]bool{}, owners: map[owner]map[chan struct{}]bool{},
		running: running, stop: stop, places: make(chan struct{}, places), lastStep: 10 * time.Second,
	}
}

// saving is the transaction that Save gives to a change. It remembers who must be told afterwards.
type saving struct {
	pgx.Tx
	recorded bool     // whether there is a new number
	people   []string // whose own state changed
	outer    *saving  // nil, unless this is a nested step
}

// Begin starts a nested step, which can be undone alone.
func (s *saving) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.Tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &saving{Tx: tx, outer: s}, nil
}

// Commit ends a nested step. Only now does the outer one remember what happened in it.
func (s *saving) Commit(ctx context.Context) error {
	if err := s.Tx.Commit(ctx); err != nil {
		return err
	}
	if s.outer != nil {
		s.outer.recorded = s.outer.recorded || s.recorded
		s.outer.people = append(s.outer.people, s.people...)
	}
	return nil
}

// Save runs a change that may call Record and StateChanged. Everything is saved, or nothing is.
// Only then are the open pages told to look: all in the workspace after a Record, and the ones of
// the people whose own state changed. If neither happened, nobody is told.
func (l *Log) Save(ctx context.Context, workspaceID string, change func(tx pgx.Tx) error) error {
	tx, err := l.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing after the last step
	saved := saving{Tx: tx}
	if err := change(&saved); err != nil {
		return err
	}
	// If the browser leaves now, the database may save the change anyway. So the last step goes on
	// without it. If that fails, nobody knows how it ended, and looking once more does no harm.
	defer l.tellAbout(workspaceID, &saved)
	last, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.lastStep)
	defer cancel()
	return tx.Commit(last)
}

// tellAbout tells the open pages about a change that Save has made.
func (l *Log) tellAbout(workspaceID string, saved *saving) {
	if saved.recorded {
		l.Announce(workspaceID)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, personID := range saved.people {
		tell(l.owners[owner{workspaceID, personID}])
	}
}

// StateChanged says that a person's own state in the workspace changed, inside a change that Save
// runs. Nobody waits for it: it takes no number and locks nothing. Give the ID as the database writes it.
func StateChanged(tx pgx.Tx, personID string) error {
	saved, ok := tx.(*saving)
	if !ok {
		return errors.New("StateChanged only works inside Save")
	}
	saved.people = append(saved.people, personID)
	return nil
}

// LoadStateWith says how to read a person's own state. There is one loader for the whole server,
// and a new one replaces it. Without one, nothing is sent.
func (l *Log) LoadStateWith(load StateLoader) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load = load
}

// LoadPlaces takes one value before each call of State, which frees the place again. While all are
// taken, sending to it waits. So slow loaders use at most half of the database connections.
func (l *Log) LoadPlaces() chan<- struct{} { return l.places }

// State returns a person's own state as it is now, as JSON. It returns nil if there is nothing to
// send, or if the server is stopping: the page then gets its state from the next server.
// Take one of the LoadPlaces first.
func (l *Log) State(ctx context.Context, workspaceID, personID string) (data json.RawMessage, err error) {
	defer func() {
		if problem := recover(); problem != nil {
			data, err = nil, fmt.Errorf("load own state: panic: %v\n%s", problem, debug.Stack())
		}
		<-l.places
	}()
	l.mu.Lock()
	load := l.load
	l.mu.Unlock()
	if load == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, loadLimit)
	defer cancel()
	defer context.AfterFunc(l.running, cancel)()
	state, err := load(ctx, workspaceID, personID)
	if l.running.Err() != nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load own state: %w", err)
	}
	data, err = json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("write own state: %w", err)
	}
	if string(data) == "null" {
		return nil, nil
	}
	return data, nil
}

// Announce tells the open pages of a workspace to look for new events. Save does it by itself.
// It's only for a change that was saved as part of something larger, and only after that.
func (l *Log) Announce(workspaceID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	tell(l.waiting[workspaceID])
}

// CheckAll tells the open pages of every workspace to look. They find nothing new, but each one
// also checks whether its person is still signed in.
func (l *Log) CheckAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, signals := range l.waiting {
		tell(signals)
	}
}

func tell(signals map[chan struct{}]bool) {
	for signal := range signals {
		select {
		case signal <- struct{}{}:
		default: // it already has a signal that it hasn't looked at
		}
	}
}

// Record gives a change the next number, inside a change that Save runs or Announce follows. From here on, other
// changes in the workspace wait until this one is saved, so number 8 never appears before 7.
// Lock everything else first: two changes that lock in a different order could wait forever.
func Record(ctx context.Context, tx pgx.Tx, workspaceID string, event Event) (number int64, err error) {
	err = tx.QueryRow(ctx, `
		WITH next AS (
			UPDATE workspaces SET last_number = last_number + 1 WHERE id = $1 RETURNING last_number
		)
		INSERT INTO events (workspace_id, number, kind, channel_id, message_id, person_id)
		SELECT $1, last_number, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid FROM next
		RETURNING number`, workspaceID, event.Kind, event.ChannelID, event.MessageID, event.PersonID).Scan(&number)
	if err != nil {
		return 0, fmt.Errorf("record event: %w", err)
	}
	if saved, ok := tx.(*saving); ok {
		saved.recorded = true
	}
	return number, nil
}

// Last returns the number of the newest change.
func (l *Log) Last(ctx context.Context, workspaceID string) (number int64, err error) {
	if err := l.db.QueryRow(ctx, "SELECT last_number FROM workspaces WHERE id = $1", workspaceID).Scan(&number); err != nil {
		return 0, fmt.Errorf("read last event number: %w", err)
	}
	return number, nil
}

// After returns the changes after a number, in order. There may be more than it returns, so ask
// until nothing is left. It returns ErrGap rather than skip a change that is no longer stored.
func (l *Log) After(ctx context.Context, workspaceID string, number int64) ([]Event, error) {
	last, err := l.Last(ctx, workspaceID) // before reading the events, so they reach at least this far
	if err != nil {
		return nil, err
	}
	rows, _ := l.db.Query(ctx, `
		SELECT number, kind, coalesce(channel_id::text, ''), coalesce(message_id::text, ''), coalesce(person_id::text, '')
		FROM events WHERE workspace_id = $1 AND number > $2 ORDER BY number LIMIT $3`, workspaceID, number, pageSize) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Event])
	if err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}
	if number > last || (len(list) == 0 && number != last) {
		return nil, ErrGap
	}
	for i, event := range list {
		if event.Number != number+int64(i)+1 {
			return nil, ErrGap
		}
	}
	return list, nil
}

// Subscribe returns a channel that gets a signal after each change in a workspace. Several
// changes may give one signal. The channel is closed when the server stops. Call done once, at the end.
func (l *Log) Subscribe(workspaceID string) (signals <-chan struct{}, done func()) {
	signal := make(chan struct{}, 1)
	return signal, subscribe(l, l.waiting, workspaceID, signal)
}

// SubscribeState is like Subscribe, for changes of a person's own state. The first signal is
// already there, so that the current state is sent once at the start.
func (l *Log) SubscribeState(workspaceID, personID string) (signals <-chan struct{}, done func()) {
	signal := make(chan struct{}, 1)
	signal <- struct{}{}
	return signal, subscribe(l, l.owners, owner{workspaceID, personID}, signal)
}

// subscribe adds a signal to one of the two lists. The result removes it again.
func subscribe[Key comparable](l *Log, list map[Key]map[chan struct{}]bool, key Key, signal chan struct{}) (done func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open.Add(1)
	if l.stopped {
		close(signal)
		return l.open.Done
	}
	if list[key] == nil {
		list[key] = map[chan struct{}]bool{}
	}
	list[key][signal] = true
	return func() {
		defer l.open.Done()
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(list[key], signal)
		if len(list[key]) == 0 {
			delete(list, key)
		}
	}
}

// Stop ends every subscription, because the server is stopping.
func (l *Log) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	l.stop()
	closeAll(l.waiting)
	closeAll(l.owners)
}

func closeAll[Key comparable](list map[Key]map[chan struct{}]bool) {
	for _, signals := range list {
		for signal := range signals {
			close(signal)
		}
	}
	clear(list)
}

// Wait returns when every subscription is done, or when ctx ends. Call it after Stop.
func (l *Log) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		l.open.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CleanUp deletes events after 7 days. A page that was away longer loads everything again.
func (l *Log) CleanUp(ctx context.Context) error {
	if _, err := l.db.Exec(ctx, "DELETE FROM events WHERE created_at < now() - interval '7 days'"); err != nil {
		return fmt.Errorf("delete old events: %w", err)
	}
	return nil
}

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"workbench/internal/accounts"
	"workbench/internal/api"
	"workbench/internal/database"
	"workbench/internal/events"
	"workbench/internal/workspaces"
)

// The page connects again after every other code.
const (
	closeSignedOut websocket.StatusCode = 4401
	closeNoAccess  websocket.StatusCode = 4404
)

// sendLimit is how long a page may take to accept one update. A slower one has to connect again.
const sendLimit = 10 * time.Second

// After a person's own state couldn't be loaded, the first pause is this long. Each one after it is twice as long.
const (
	firstPause   = time.Second
	longestPause = 30 * time.Second // so a page has the current state soon after the problem is over
)

// always is a signal that is always there.
var always = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

// WatchWorkspace opens a connection that sends every change in the workspace, in order. It also
// sends the person's own state, at the start and after each change of it.
// The access check has already run once. After that, the connection checks again by itself.
func (s server) WatchWorkspace(w http.ResponseWriter, r *http.Request, _ string, params api.WatchWorkspaceParams) {
	// A browser can't add a header to a WebSocket, so the address says whose page it is. The connection
	// keeps the session it started with, so nobody who signs in later can take it over.
	if params.Account != nil && !isPageOf(accountOf(r), *params.Account) {
		writeProblem(w, accounts.ErrNotSignedIn)
		return
	}
	after := int64(-1) // the page has nothing yet
	if params.After != nil {
		var err error
		if after, err = strconv.ParseInt(*params.After, 10, 64); err != nil || after < 0 {
			writeProblem(w, accounts.InvalidError{Message: "The request can't be read."})
			return
		}
	}
	workspaceID, personID := workspaceOf(r).ID, accountOf(r).ID
	changes, done := s.events.Subscribe(workspaceID) // before reading, so no change slips in between
	defer done()
	own, ownDone := s.events.SubscribeState(workspaceID, personID)
	defer ownDone()

	conn, err := websocket.Accept(w, r, nil) // it refuses other websites
	if err != nil {
		return // Accept has already answered
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context()) // pages only listen. ctx ends when they leave
	page := liveConnection{server: s, conn: conn, workspaceID: workspaceID, personID: personID, sessionCode: sessionCode(r)}
	err = page.run(ctx, after, changes, own)
	switch {
	case errors.Is(err, accounts.ErrNotSignedIn):
		conn.Close(closeSignedOut, "not signed in")
	case errors.Is(err, workspaces.ErrNotFound):
		conn.Close(closeNoAccess, "no access")
	case errors.Is(err, errStopping):
		conn.Close(websocket.StatusGoingAway, "the server is stopping")
	case errors.Is(err, errPageGone) || ctx.Err() != nil:
		// Pages come and go. That's no problem of ours.
	case database.Unavailable(err):
		conn.Close(websocket.StatusTryAgainLater, databaseMessage)
	default:
		slog.Error("live connection", "error", err)
		conn.Close(websocket.StatusInternalError, "something went wrong")
	}
}

var (
	errStopping = errors.New("the server is stopping")
	errPageGone = errors.New("the page doesn't answer")
)

type liveConnection struct {
	server
	conn        *websocket.Conn
	workspaceID string
	personID    string
	sessionCode string
}

// run sends updates until something ends the connection, and returns the reason.
// It looks for numbered changes after a signal in changes, and at the person's own state after one in own.
func (c liveConnection) run(ctx context.Context, after int64, changes, own <-chan struct{}) error {
	number, err := c.start(ctx, after)
	if err != nil {
		return err
	}
	beat := time.NewTicker(c.beat)
	defer beat.Stop()
	more := true // there may be numbered changes to send
	look := own  // nil after the state couldn't be loaded, until again comes
	var again <-chan time.Time
	var pause time.Duration
	var place chan<- struct{} // nil, unless the state must be loaded and waits for its turn
	for {
		// One part at a time, so that a lot of changes can't hold up everything else.
		var next <-chan struct{}
		if more {
			if number, more, err = c.catchUp(ctx, number); err != nil {
				return err
			}
			if more {
				next = always
			}
		}
		select {
		case <-next:
		case _, open := <-changes:
			if !open {
				return errStopping
			}
			more = true
		case _, open := <-look:
			if !open {
				return errStopping
			}
			place = c.events.LoadPlaces()
		case <-again:
			place = c.events.LoadPlaces()
		case place <- struct{}{}:
			place = nil
			loaded, err := c.sendState(ctx, number)
			if err != nil {
				return err
			}
			if loaded {
				look, again, pause = own, nil, 0
			} else {
				pause = nextPause(pause)
				look, again = nil, time.After(spread(pause))
			}
		case <-beat.C:
			// The ping finds pages that are gone, and "alive" lets the page notice if we are.
			if err := c.ping(ctx); err != nil {
				return err
			}
			if err := c.send(ctx, api.LiveUpdate{Kind: api.Alive, Number: number}); err != nil {
				return err
			}
			more = true // this also checks access
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func nextPause(last time.Duration) time.Duration {
	return min(max(2*last, firstPause), longestPause)
}

// spread makes half of a pause random, so that not every page tries again at the same moment.
func spread(pause time.Duration) time.Duration {
	return pause/2 + rand.N(pause/2+1)
}

// start tells the page from which number the updates follow.
func (c liveConnection) start(ctx context.Context, after int64) (number int64, err error) {
	if after < 0 {
		return c.reload(ctx)
	}
	_, err = c.events.After(ctx, c.workspaceID, after)
	if errors.Is(err, events.ErrGap) {
		return c.reload(ctx)
	}
	if err != nil {
		return 0, err
	}
	return after, c.send(ctx, api.LiveUpdate{Kind: api.Ready, Number: after})
}

// reload tells the page to load everything again. What it then loads is at least as new as the
// number, and the changes after the number follow. So it may see one twice, but never miss one.
func (c liveConnection) reload(ctx context.Context) (number int64, err error) {
	number, err = c.events.Last(ctx, c.workspaceID)
	if err != nil {
		return 0, err
	}
	reload := true
	return number, c.send(ctx, api.LiveUpdate{Kind: api.Ready, Number: number, Reload: &reload})
}

// catchUp sends the changes after a number, if the person may still see them.
// It returns the new number, and whether there may be more.
func (c liveConnection) catchUp(ctx context.Context, number int64) (int64, bool, error) {
	list, err := c.events.After(ctx, c.workspaceID, number)
	if errors.Is(err, events.ErrGap) {
		if err := c.checkAccess(ctx); err != nil {
			return number, false, err
		}
		number, err = c.reload(ctx)
		return number, true, err
	}
	if err != nil {
		return number, false, err
	}
	if len(list) == 0 {
		return number, false, c.checkAccess(ctx) // a quiet page must notice too that it lost access
	}
	var ids, channelIDs []string
	for _, event := range list {
		if event.MessageID != "" {
			ids = append(ids, event.MessageID)
		}
		if event.ChannelID != "" {
			channelIDs = append(channelIDs, event.ChannelID)
		}
	}
	// Texts come as they are now. A message that was deleted since is only sent as deleted.
	found, err := c.messages.Find(ctx, c.workspaceID, ids)
	if err != nil {
		return number, false, err
	}
	// Checked after reading, so nothing written after losing access can get through.
	if err := c.checkAccess(ctx); err != nil {
		return number, false, err
	}
	visible, err := c.channels.Visible(ctx, c.workspaceID, c.personID, channelIDs) // after reading, for the same reason
	if err != nil {
		return number, false, err
	}
	for _, event := range list {
		hidden := event.ChannelID != "" && !visible[event.ChannelID]
		if hidden || (event.PersonID != "" && event.PersonID != c.personID) {
			number = event.Number // the page never hears that there was something
			continue
		}
		if event.PersonID != "" && event.ChannelID != "" {
			// The person was added to this channel. Its earlier changes were left out here, maybe a
			// moment ago, and the page may still show the channel from before.
			number, err = c.reload(ctx)
			return number, true, err
		}
		update := api.LiveUpdate{Kind: api.LiveUpdateKind(event.Kind), Number: event.Number}
		if event.ChannelID != "" {
			update.ChannelId = &event.ChannelID
		}
		if event.MessageID != "" {
			update.MessageId = &event.MessageID
			if message, ok := found[event.MessageID]; ok {
				current := messageToAPI(message)
				update.Message = &current
			} else {
				update.Kind = api.MessageDeleted
			}
		}
		if err := c.send(ctx, update); err != nil {
			return number, false, err
		}
		number = event.Number
	}
	return number, true, nil
}

// sendState sends all of the person's own state, if there is any. The signal came after the change was
// saved, so what it loads now is new enough. A change after that gives another signal.
// If loading fails, the connection stays, because numbered changes still work.
func (c liveConnection) sendState(ctx context.Context, number int64) (loaded bool, err error) {
	state, err := c.events.State(ctx, c.workspaceID, c.personID)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		if database.Unavailable(err) {
			return false, err
		}
		slog.Error("live connection", "error", err)
		return false, nil
	}
	if state == nil {
		return true, nil
	}
	// Checked after loading, for the same reason as in catchUp.
	if err := c.checkAccess(ctx); err != nil {
		return false, err
	}
	return true, c.send(ctx, api.LiveUpdate{Kind: api.OwnState, Number: number, State: state})
}

func (c liveConnection) checkAccess(ctx context.Context) error {
	account, _, err := c.accounts.SignedIn(ctx, c.sessionCode)
	if err != nil {
		return err
	}
	_, err = c.workspaces.Access(ctx, c.workspaceID, account.ID)
	return err
}

func (c liveConnection) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	if err := c.conn.Ping(ctx); err != nil {
		return errors.Join(errPageGone, err)
	}
	return nil
}

func (c liveConnection) send(ctx context.Context, update api.LiveUpdate) error {
	data, err := json.Marshal(update)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
		return errors.Join(errPageGone, err)
	}
	return nil
}

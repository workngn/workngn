package messages_test

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"workbench/internal/channels"
	"workbench/internal/inbox"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/tickets"
	"workbench/internal/unread"
)

func TestShortestCountFailure(t *testing.T) {
	row := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}
	got := shortestCounts(row, func(row []int) bool {
		// 4 and 5 go only together, as "leave" and "join" do.
		return slices.Contains(row, 3) && slices.Contains(row, 8) && slices.Contains(row, 4) == slices.Contains(row, 5)
	})
	if !slices.Equal(got, []int{3, 8}) {
		t.Fatalf("shortest failure %v", got)
	}
}

// shortestCounts takes out steps as long as the rest still fails: first many at once, then every one and every two.
func shortestCounts[T any](row []T, fails func([]T) bool) []T {
	for width := len(row) / 2; width > 1; width /= 2 {
		for start := 0; start+width <= len(row); {
			if fewer := slices.Concat(row[:start], row[start+width:]); fails(fewer) {
				row = fewer
			} else {
				start += width
			}
		}
	}
again:
	for i := range row {
		one := slices.Concat(row[:i], row[i+1:])
		if fails(one) {
			row = one
			goto again
		}
		for j := i; j < len(one); j++ {
			if two := slices.Concat(one[:j], one[j+1:]); fails(two) {
				row = two
				goto again
			}
		}
	}
	return row
}

// COUNT_SEED replays one run. COUNT_RUNS adds fresh seeds for longer local runs.
func TestMessageCounts(t *testing.T) {
	ctx := t.Context()
	seeds := []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	limited := false
	if value := os.Getenv("COUNT_SEED"); value != "" {
		seed, err := strconv.ParseUint(value, 10, 64)
		must(t, err)
		seeds = []uint64{seed}
	} else if value := os.Getenv("COUNT_RUNS"); value != "" {
		runs, err := strconv.Atoi(value)
		must(t, err)
		for range runs {
			seeds = append(seeds, rand.Uint64())
		}
	} else {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		limited = true
	}
	began := time.Now()
	for i, seed := range seeds {
		if limited && time.Since(began) > 10*time.Second {
			t.Logf("this computer is busy: only %d of %d rows", i, len(seeds))
			return
		}
		if !t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			t.Logf("COUNT_SEED=%d", seed)
			row := countActions(seed, 40)
			step, diff := runCounts(ctx, t, row)
			if diff == "" {
				return
			}
			t.Logf("after %v: %s", row[:step], diff)
			best := row[:step]
			defer func() {
				if ctx.Err() != nil {
					t.Logf("Shortest so far %v. Replay COUNT_SEED=%d without the limit", best, seed)
				}
			}()
			fails := func(candidate []countAction) bool {
				must(t, ctx.Err())
				if !possibleCounts(candidate) {
					return false
				}
				var failure string
				if !t.Run("replay", func(t *testing.T) { _, failure = runCounts(ctx, t, candidate) }) {
					t.FailNow()
				}
				if failure != "" && len(candidate) < len(best) {
					best = slices.Clone(candidate)
				}
				return failure != ""
			}
			shortest := shortestCounts(row[:step], fails)
			t.Fatalf("COUNT_SEED=%d shortest failing sequence (verb person room message target): %v", seed, shortest)
		}) {
			return
		}
	}
}

type countServer struct {
	setup
	users, rooms [4]string
	numbers      map[int]int64
	ticket       *tickets.Service
	done         map[[2]int]string // the row in the inbox, by person and message
	cleared      [4]time.Time
}

func startCounts(ctx context.Context, t *testing.T) *countServer {
	s := setUp(t)
	users := [4]string{s.ana, s.bo, s.person(t, "dee"), s.person(t, "eli")}
	hidden, err := s.channels.CreatePrivate(ctx, s.acme, s.ana, "plans")
	must(t, err)
	rooms := [4]string{s.general, s.channel(t, "public"), hidden.ID, s.direct(t, s.ana, users[1:]...).general}
	for _, user := range users[1:] {
		_, err = s.channels.Join(ctx, s.acme, rooms[1], user)
		must(t, err)
		must(t, s.AddPerson(ctx, s.acme, rooms[2], s.ana, user))
	}
	_, err = projects.New(s.pool, s.log).Create(ctx, s.acme, s.ana, id(100), "Shop", "SHOP", s.general)
	must(t, err)
	service := tickets.New(s.pool, s.log, nil)
	_, err = service.Create(ctx, s.acme, s.ana, id(100), id(101), "Check totals", "", tickets.Todo)
	must(t, err)
	server := &countServer{setup: s, users: users, rooms: rooms, numbers: map[int]int64{}, done: map[[2]int]string{}, ticket: service}
	// Read setup notices before starting each thread.
	for h, room := range rooms {
		for _, user := range users {
			must(t, s.MarkRead(ctx, s.acme, room, "", user, 1000000))
		}
		must(t, server.act(ctx, countAction{"write", 0, h, h + 1, 0}))
	}
	return server
}

func (s *countServer) act(ctx context.Context, x countAction) error {
	w := s.acme
	u, h, n := s.users[x.who], s.rooms[x.room], x.msg
	root := id(x.room + 1)
	body := "post"
	if x.target != 0 && x.verb != "edit out" {
		body += " " + at(s.users[x.target])
	}
	if x.verb == "everyone" {
		body += " " + atChannel
	}
	var err error
	switch x.verb {
	case "write", "mention", "everyone", "reply":
		var post messages.Message
		if x.verb == "reply" {
			post, err = s.SendReply(ctx, w, h, u, root, id(n), body, false)
		} else {
			post, err = s.Send(ctx, w, h, u, id(n), body)
		}
		s.numbers[n] = post.Number
	case "edit in", "edit out":
		_, err = s.Edit(ctx, w, h, id(n), u, body)
	case "delete":
		err = s.Delete(ctx, w, h, id(n), u)
	case "read", "read thread":
		if x.verb == "read" {
			root = ""
		}
		err = s.MarkRead(ctx, w, h, root, u, s.numbers[n])
	case "done", "clear":
		page, e := s.Inbox(ctx, w, u, false, "")
		if e != nil {
			return e
		}
		if len(page.Items) == 0 {
			return fmt.Errorf("empty inbox")
		}
		if x.verb == "clear" {
			s.cleared[x.who], err = s.ClearInbox(ctx, w, u, page.Items[0].ID)
			return err
		}
		for _, item := range page.Items {
			if item.MessageID == id(n) {
				s.done[[2]int{x.who, n}] = item.ID
				return s.SetDone(ctx, w, u, item.ID, true)
			}
		}
		return fmt.Errorf("no row shows message %d", n)
	case "undo":
		err = s.SetDone(ctx, w, u, s.done[[2]int{x.who, n}], false)
	case "unclear":
		err = s.UnclearInbox(ctx, w, u, s.cleared[x.who])
	case "unmute":
		_, err = s.channels.SetNotify(ctx, w, h, u, channels.NotifyMentions)
	case "add":
		if err = s.AddPerson(ctx, w, h, s.ana, u); err != nil {
			return err
		}
		var line int64
		err = s.pool.QueryRow(ctx, "SELECT last_number FROM workspaces WHERE id = $1", w).Scan(&line)
		s.numbers[addedLine+x.who] = line
	case "mute":
		_, err = s.channels.SetNotify(ctx, w, h, u, channels.NotifyMuted)
	case "follow", "stop":
		err = s.Follow(ctx, w, h, root, u, x.verb == "follow")
	case "leave":
		_, err = s.channels.Leave(ctx, w, h, u)
	case "join":
		_, err = s.channels.Join(ctx, w, h, u)
	case "remove":
		err = s.channels.RemovePerson(ctx, w, h, s.ana, u)
	case "archive":
		_, err = s.channels.Archive(ctx, w, h, u)
	case "restore":
		_, err = s.channels.Restore(ctx, w, h, u)
	case "assign":
		_, err = s.ticket.Change(ctx, w, id(101), s.ana, tickets.Changes{AssigneeID: &u})
	case "finish":
		status := tickets.Done
		_, err = s.ticket.Change(ctx, w, id(101), u, tickets.Changes{Status: &status})
	default:
		panic(x.verb)
	}
	return err
}

func runCounts(ctx context.Context, t *testing.T, row []countAction) (int, string) {
	must(t, ctx.Err())
	s, m := startCounts(ctx, t), newCounts()
	for i, x := range row {
		if err := s.act(ctx, x); err != nil {
			must(t, ctx.Err())
			return i + 1, fmt.Sprintf("%v: %v", x, err)
		}
		m.apply(x)
		for u, user := range s.users {
			if diff := s.compare(ctx, t, user, m.unread(u), m.rows(u)); diff != "" {
				return i + 1, fmt.Sprintf("person %d: %s", u, diff)
			}
		}
	}
	return len(row), ""
}

func (s *countServer) compare(ctx context.Context, t *testing.T, user string, ranges map[countPlace]countRange, rows map[string]countRow) string {
	places, err := unread.Load(ctx, s.pool, s.acme, user)
	must(t, err)
	for _, got := range places {
		h := slices.Index(s.rooms[:], got.ChannelID)
		key := countPlace{h, 0}
		if got.ThreadID != "" {
			if got.ThreadID != id(h+1) {
				return fmt.Sprintf("unexpected thread %s", got.ThreadID)
			}
			key.thread = 1
		}
		want := ranges[key]
		if got.First != s.numbers[want.first] || got.Newest != s.numbers[want.last] || got.Mention != s.numbers[want.mention] {
			return fmt.Sprintf("place %+v: first/newest/mention %d/%d/%d, want %d/%d/%d", key, got.First, got.Newest, got.Mention, s.numbers[want.first], s.numbers[want.last], s.numbers[want.mention])
		}
		delete(ranges, key)
	}
	if len(ranges) > 0 {
		return fmt.Sprintf("missing unread %v", ranges)
	}
	open, _, err := inbox.Summary(ctx, s.pool, s.acme, user)
	must(t, err)
	page, err := s.Inbox(ctx, s.acme, user, false, "")
	must(t, err)
	got := map[string]countRow{}
	for _, item := range page.Items {
		key := item.Kind
		if key == "mention" || key == "reply" {
			root := item.ThreadID
			if root == "" {
				root = item.MessageID
			}
			key = "unknown " + root
			for n := range s.numbers {
				if root == id(n) {
					key = fmt.Sprint("thread ", n)
				}
			}
		}
		got[key] = countRow{item.Count, item.Mentions}
	}
	if open != len(rows) || len(page.Items) != len(rows) || page.Earlier || !maps.Equal(got, rows) {
		return fmt.Sprintf("inbox count %d, rows %v, want %d %v", open, got, len(rows), rows)
	}
	return ""
}

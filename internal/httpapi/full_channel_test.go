package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/api"
	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/unread"
)

// Count only the action's SQL. Live readers have their own contexts.
type channelQueries struct{}

func (channelQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if n, ok := ctx.Value(channelQueries{}).(*int); ok && !strings.HasPrefix(q.SQL, "begin") && q.SQL != "commit" {
		*n++
	}
	return ctx
}
func (channelQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestFullChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var small, large map[string]int
	t.Run("three", func(t *testing.T) { small = runChannel(t, ctx, 3, 0) })
	t.Run("three hundred", func(t *testing.T) { large = runChannel(t, ctx, 300, 60) })
	for action, n := range small {
		t.Logf("%s: 3 people %d queries, 300 people %d", action, n, large[action])
		if n == 0 || large[action] != n {
			t.Errorf("%s: query count changed", action)
		}
	}
}

type channelChange struct {
	kind api.LiveUpdateKind
	id   string
}

func runChannel(t *testing.T, ctx context.Context, size, online int) map[string]int {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var db *pgxpool.Pool
	var log *events.Log
	host := newBrowserWithBeat(t, true, time.Minute, func(s *server) {
		cfg := s.db.(*pgxpool.Pool).Config()
		cfg.ConnConfig.Tracer = channelQueries{}
		var err error
		db, err = pgxpool.NewWithConfig(ctx, cfg)
		check(err)
		t.Cleanup(db.Close)
		log = events.New(db)
		s.events = log
		LoadOwnState(log, db)
	})
	t.Cleanup(log.Stop)
	chat := messages.New(db, log)
	rooms := channels.New(db, log)
	clients := make([]*browser, max(1, online))
	for i := range clients {
		clients[i] = host.another()
		name := fmt.Sprintf("member%03d", i)
		body := strings.NewReplacer("Ana", name, "ana@", name+"@").Replace(anaDetails)
		clients[i].expect("POST", "/api/v1/accounts", body, 201, "")
	}
	w := clients[0].createWorkspace("Company")
	joins := min(20, size-2)
	_, err := db.Exec(ctx, `INSERT INTO users (name,email,password_hash)
        SELECT name,name||'@example.com','-' FROM (
            SELECT 'member'||lpad(i::text,3,'0') AS name FROM generate_series($1::int,$2::int) i) names`, len(clients), size+joins-1)
	check(err)
	rows, _ := db.Query(ctx, "SELECT id::text FROM users ORDER BY name")
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	check(err)
	_, err = db.Exec(ctx, `INSERT INTO members (workspace_id,user_id,role) SELECT $1,unnest($2::uuid[]),'member'`, w, ids[1:])
	check(err)
	room, err := rooms.Create(ctx, w, ids[0], "company")
	check(err)
	c := room.ID
	_, err = db.Exec(ctx, `INSERT INTO channel_members (workspace_id,channel_id,user_id) SELECT $1,$2,unnest($3::uuid[])`, w, c, ids[1:size])
	check(err)
	counts := map[string]int{}
	count := func() context.Context {
		return context.WithValue(ctx, channelQueries{}, new(int))
	}
	finish := func(action string, call context.Context, err error) {
		t.Helper()
		check(err)
		counts[action] = *call.Value(channelQueries{}).(*int)
	}
	call := count()
	people, err := rooms.People(call, w, c, ids[0])
	finish("people", call, err)
	if len(people) != size {
		t.Fatalf("got %d people", len(people))
	}
	for i, p := range people {
		if p.ID != ids[i] {
			t.Fatalf("wrong member %d", i)
		}
	}

	start, err := log.Last(ctx, w)
	check(err)
	pages := make([]*livePage, online)
	for i := range pages {
		pages[i] = clients[i].watch("/api/v1/workspaces/"+w, "")
		if ready := pages[i].next(); ready.Kind != api.Ready || ready.Number != start {
			t.Fatalf("page %d: %+v", i, ready)
		}
	}
	var changes []channelChange
	record := func(kind api.LiveUpdateKind, id string) int64 {
		changes = append(changes, channelChange{kind, id})
		return start + int64(len(changes))
	}
	seen := make([]int, online)
	states := make([]api.PersonState, online)
	readState := func(i int, update api.LiveUpdate) {
		if update.Kind != api.OwnState {
			t.Fatalf("page %d got an extra change: %s %d", i, update.Kind, update.Number)
		}
		data, err := json.Marshal(update.State)
		check(err)
		var state api.PersonState
		check(json.Unmarshal(data, &state))
		states[i] = state
	}
	catchUp := func(i int) {
		t.Helper()
		for seen[i] < len(changes) {
			got := pages[i].next()
			if got.Kind == api.OwnState {
				readState(i, got)
				continue
			}
			want := changes[seen[i]]
			number := start + int64(seen[i]) + 1
			id := ""
			if got.MessageId != nil {
				id = *got.MessageId
			}
			if got.Number != number || got.Kind != want.kind || id != want.id || got.ChannelId == nil || *got.ChannelId != c {
				t.Fatalf("page %d got %d %s %s, want %d %+v", i, got.Number, got.Kind, id, number, want)
			}
			seen[i]++
		}
	}

	// Leave one reader behind while everyone else keeps catching up.
	drain := func() {
		for i := 0; i < online-1; i++ {
			catchUp(i)
		}
	}
	var posts []channelPost
	send := func(n, author int, text, action string, reply bool) {
		t.Helper()
		id := messageID(n)
		call := count()
		var sent messages.Message
		var err error
		if reply {
			sent, err = chat.SendReply(call, w, c, ids[author], messageID(1), id, text, false)
		} else {
			sent, err = chat.Send(call, w, c, ids[author], id, text)
		}
		finish(action, call, err)
		number := record(api.MessageSent, id)
		if number != sent.Number {
			t.Fatalf("message %d got number %d, want %d", n, sent.Number, number)
		}
		if reply {
			record(api.MessageChanged, messageID(1))
		}
		posts = append(posts, channelPost{number, id, author, reply, text == "<@channel>", n == 20})
		if n == 20 {
			if len(sent.Mentions) != min(40, size)-1 {
				t.Fatalf("only %d names", len(sent.Mentions))
			}
			for i, p := range sent.Mentions {
				if p.ID != people[i+1].ID || p.Name != people[i+1].Name {
					t.Fatalf("wrong mention %d", i)
				}
			}
		}
	}
	for i := range min(size, 10) {
		send(i+1, i, "News", "send", false)
	}
	send(11, 1, "<@channel>", "mention", false)
	send(12, 0, "<@channel>", "mention", false)
	drain()
	followers := min(size, 40)
	var names []string
	for _, id := range ids[1:followers] {
		names = append(names, "<@person:"+id+">")
	}
	send(20, 0, strings.Join(names, " "), "first reply with names", true)
	for i := range 60 {
		send(21+i, i%min(10, size), "Reply", "reply", true)
		if i%20 == 19 {
			drain()
		}
	}

	if online > 0 {
		catchUp(online - 1)
	}
	react := func(ctx context.Context, i int) error {
		return chat.React(ctx, w, c, messageID(2), ids[i], "👍", true)
	}
	call = count()
	finish("reaction", call, react(call, 0))
	record(api.MessageChanged, messageID(2))
	// Two people choose the same emoji at once. Both change the same message.
	done := make(chan error, 2)
	for _, i := range []int{1, 2} {
		go func() { done <- react(ctx, i) }()
	}
	for range 2 {
		check(<-done)
		record(api.MessageChanged, messageID(2))
	}
	reactors := min(80, size)
	for i := 3; i < reactors; i++ {
		check(react(ctx, i))
		record(api.MessageChanged, messageID(2))
		if i%20 == 19 {
			drain()
		}
	}
	found, err := chat.Find(ctx, w, []string{messageID(2)})
	check(err)
	reactions := found[messageID(2)].Reactions
	if len(reactions) != 1 || len(reactions[0].People) != reactors {
		t.Fatalf("reactions: %+v", reactions)
	}
	var reacted []string
	for _, p := range reactions[0].People {
		reacted = append(reacted, p.ID)
	}
	if !slices.Equal(reacted, ids[:reactors]) {
		reacted[1], reacted[2] = reacted[2], reacted[1]
		if !slices.Equal(reacted, ids[:reactors]) {
			t.Fatal("wrong reaction names or order")
		}
	}

	// The slow reader sees the whole run of reactions in one go.
	drain()
	if online > 0 {
		catchUp(online - 1)
	}
	var recipients int
	check(db.QueryRow(ctx, "SELECT count(*) FROM inbox_items WHERE workspace_id=$1 AND message_id=$2", w, messageID(12)).Scan(&recipients))
	if recipients != size-1 {
		t.Fatalf("before deletion: %d inboxes", recipients)
	}
	call = count()
	finish("delete", call, chat.Delete(call, w, c, messageID(12), ids[0]))
	record(api.MessageDeleted, messageID(12))
	marks := make([]int64, len(ids))
	for i := size; i < len(ids); i++ {
		marks[i] = start + int64(len(changes))
		call = count()
		_, err = rooms.Join(call, w, c, ids[i])
		finish("join", call, err)
		record(api.ChannelsChanged, "")
	}
	left := min(5, joins)
	for i := range left {
		call = count()
		_, err = rooms.Leave(call, w, c, ids[size+i])
		finish("leave", call, err)
		record(api.ChannelsChanged, "")
	}
	// A final post from a closed page gives every open page a new mark.
	send(100, size-1, "Welcome", "send", false)
	for i := range pages {
		catchUp(i)
		for len(states[i].Unread) == 0 || states[i].Unread[0].Newest != posts[len(posts)-1].number {
			check(ctx.Err())
			readState(i, pages[i].next())
		}
		pages[i].conn.CloseNow()
	}
	for i, id := range ids {
		want, open := checkChannelPerson(t, ctx, db, chat, w, c, id, i, marks[i], i < size || i >= size+left, i < followers, posts)
		if i < online {
			var live []unread.Place
			for _, p := range states[i].Unread {
				place := unread.Place{ChannelID: p.ChannelId, ReadTo: p.ReadTo, First: p.First, Newest: p.Newest}
				if p.ThreadId != nil {
					place.ThreadID = *p.ThreadId
				}
				if p.Mention != nil {
					place.Mention = *p.Mention
				}
				live = append(live, place)
			}
			if !slices.Equal(live, want) || states[i].Inbox.Open != open {
				t.Fatalf("page %d: unread %+v, open %d, want %+v and %d", i, live, states[i].Inbox.Open, want, open)
			}
		}
	}
	// Also read a single reaction with every original member, in order.
	_, err = db.Exec(ctx, `INSERT INTO reactions (workspace_id,message_id,emoji,user_id,number)
        SELECT $1,$2,'👍',person,n FROM unnest($3::uuid[]) WITH ORDINALITY AS r(person,n)`, w, messageID(3), ids[:size])
	check(err)
	call = count()
	found, err = chat.Find(call, w, []string{messageID(3)})
	finish("reaction names", call, err)
	reactions = found[messageID(3)].Reactions
	if len(reactions) != 1 || len(reactions[0].People) != size {
		t.Fatal("incomplete reaction")
	}
	for i, p := range reactions[0].People {
		if p.ID != people[i].ID || p.Name != people[i].Name {
			t.Fatalf("wrong reaction name %d", i)
		}
	}
	return counts
}

type channelPost struct {
	number                 int64
	id                     string
	author                 int
	reply, everyone, named bool
}

func checkChannelPerson(t *testing.T, ctx context.Context, db *pgxpool.Pool, chat *messages.Service, w, c, id string, i int, mark int64, joined, follows bool, posts []channelPost) ([]unread.Place, int) {
	t.Helper()
	channel := unread.Place{ChannelID: c, ReadTo: mark}
	thread := unread.Place{ChannelID: c, ThreadID: messageID(1)}
	var items []string
	groups := map[string]bool{}
	for _, post := range posts {
		if post.named {
			thread.ReadTo = post.number - 1
		}
		if post.author == i || post.id == messageID(12) {
			continue
		}
		place := &channel
		if post.reply {
			if !follows {
				continue
			}
			place = &thread
			groups[messageID(1)] = true
		} else if !joined || post.number <= mark {
			continue
		}
		if place.First == 0 {
			place.First = post.number
		}
		place.Newest = post.number
		if post.everyone || post.named {
			place.Mention = post.number
			if !post.reply {
				groups[post.id] = true
			}
			items = append(items, post.id+" mention")
		} else if post.reply {
			items = append(items, post.id+" reply")
		}
	}
	var want []unread.Place
	for _, place := range []unread.Place{channel, thread} {
		if place.First != 0 {
			want = append(want, place)
		}
	}
	got, err := unread.Load(ctx, db, w, id)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("member %d unread %+v, want %+v: %v", i, got, want, err)
	}
	rows, _ := db.Query(ctx, `SELECT message_id::text || ' ' || kind || CASE WHEN done_at IS NULL THEN '' ELSE ' done' END
        FROM inbox_items WHERE workspace_id=$1 AND user_id=$2 ORDER BY message_id`, w, id)
	actual, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || !slices.Equal(actual, items) {
		t.Fatalf("member %d inbox %v, want %v: %v", i, actual, items, err)
	}
	rows, _ = db.Query(ctx, "SELECT thread_id::text FROM thread_followers WHERE workspace_id=$1 AND user_id=$2 AND following", w, id)
	threads, err := pgx.CollectRows(rows, pgx.RowTo[string])
	var expected []string
	if follows {
		expected = []string{messageID(1)}
	}
	if err != nil || !slices.Equal(threads, expected) {
		t.Fatalf("member %d follows %v, want %v: %v", i, threads, expected, err)
	}
	page, err := chat.Inbox(ctx, w, id, false, "")
	total := 0
	for _, item := range page.Items {
		total += item.Count
	}
	if err != nil || page.Earlier || len(page.Items) != len(groups) || total != len(items) {
		t.Fatalf("member %d sees %d inbox messages, want %d: %v", i, total, len(items), err)
	}
	return want, len(groups)
}

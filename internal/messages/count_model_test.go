package messages_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

const (
	generalRoom = iota
	publicRoom
	privateRoom
	conversation
)

// Each room has a first message from person zero, numbered room+1, and the replies go to it.
// Other numbers are stable names, independent of database IDs and clocks.
type countAction struct {
	verb                   string
	who, room, msg, target int
}

// What people do most often is there several times.
var countVerbs = []string{
	"write", "write", "write", "reply", "reply", "reply", "mention", "mention", "everyone",
	"edit in", "edit in", "edit out", "delete", "read", "read", "read thread", "read thread",
	"done", "done", "undo", "undo", "clear", "unclear", "mute", "unmute", "follow", "stop",
	"leave", "join", "remove", "add", "archive", "restore", "restore", "assign", "finish",
}

// countActions chooses a row of actions by chance. The same seed always gives the same row.
func countActions(seed uint64, length int) []countAction {
	r := rand.New(rand.NewPCG(seed, 822))
	m := newCounts()
	var row []countAction
	for next := 5; len(row) < length; {
		// First what to do, then who does it where. So what is seldom possible comes up as well.
		verb := countVerbs[r.IntN(len(countVerbs))]
		from, to, targets := 0, 0, 1
		switch verb {
		case "write", "everyone":
			from, to = next, next
		case "reply", "mention":
			from, to, targets = next, next, 4
		case "edit in", "edit out":
			from, to, targets = 1, next-1, 4
		case "delete", "read", "read thread", "done", "undo":
			from, to = 1, next-1
		}
		var possible []countAction
		for who := range 4 {
			for room := range 4 {
				for msg := from; msg <= to; msg++ {
					for target := range targets {
						if x := (countAction{verb, who, room, msg, target}); m.can(x) {
							possible = append(possible, x)
						}
					}
				}
			}
		}
		if len(possible) == 0 {
			continue
		}
		x := possible[r.IntN(len(possible))]
		if x.msg == next {
			next++
		}
		m.apply(x)
		row = append(row, x)
	}
	return row
}

// can says whether somebody can do this now. So a row stays possible when steps are taken out of it.
func (m *countModel) can(x countAction) bool {
	p, h := &m.people[x.who], x.room
	post, sent := m.posts[x.msg]
	reaches := x.target != x.who && m.people[x.target].joined[h]
	switch x.verb {
	case "done":
		return sent && post.room == h && m.newestOpen(x.who, x.msg)
	case "undo":
		return sent && post.room == h && p.items[x.msg].batch != 0 && p.items[x.msg].batch == p.done[x.msg]
	case "clear":
		return h == 0 && len(m.rows(x.who)) > 0
	case "unclear":
		return h == 0 && p.cleared != 0
	case "assign":
		return h == 0 && x.who != 0 && m.ticket == 0
	case "finish":
		return h == 0 && x.who != 0 && m.ticket == 1
	case "restore":
		return x.who == 0 && m.archived[h]
	}
	if m.archived[h] {
		return false
	}
	switch x.verb {
	case "write":
		return p.joined[h] && !sent
	case "everyone":
		return p.joined[h] && !sent && h != conversation
	case "reply":
		return p.joined[h] && !sent && (x.target == 0 || reaches)
	case "mention":
		return p.joined[h] && !sent && x.target != 0 && reaches
	}
	own := sent && post.room == h && post.author == x.who && p.joined[h] && !post.deleted && x.msg > 4
	sees := p.joined[h] || h == publicRoom
	switch x.verb {
	case "edit in":
		return own && !post.reply && !post.everyone && h != conversation && post.target == 0 && x.target != 0 && reaches
	case "edit out":
		return own && !post.reply && h != conversation && post.target != 0 && post.target == x.target
	case "delete":
		return own
	case "read":
		return p.joined[h] && sent && post.room == h && !post.deleted && !post.reply
	case "read thread":
		return sees && sent && post.room == h && !post.deleted && (post.reply || x.msg == h+1)
	case "mute", "unmute":
		return p.joined[h] && h != conversation && p.muted[h] == (x.verb == "unmute")
	case "follow", "stop":
		return sees && (p.following[h] == 1) == (x.verb == "stop")
	case "leave":
		return x.who != 0 && h == publicRoom && p.joined[h]
	case "join":
		return h == publicRoom && !p.joined[h]
	case "remove": // once, because each time leaves a line of its own in the inbox
		return x.who != 0 && h == privateRoom && p.joined[h] && !p.removed
	case "add":
		return h == privateRoom && !p.joined[h]
	case "archive":
		return x.who == 0 && (h == publicRoom || h == privateRoom)
	}
	panic(x.verb)
}

// newestOpen says whether a message is the line that its row in the inbox shows.
func (m *countModel) newestOpen(u, n int) bool {
	items := m.people[u].items
	if item, ok := items[n]; !ok || item.batch != 0 {
		return false
	}
	for _, k := range m.order[slices.Index(m.order, n)+1:] {
		if item, ok := items[k]; ok && item.batch == 0 && m.rowOf(item) == m.rowOf(items[n]) {
			return false
		}
	}
	return true
}

type countPost struct {
	room, author int
	target       int // whom it mentions by name, or 0
	reply        bool
	everyone     bool
	deleted      bool
}

type countItem struct {
	kind             string
	room, msg, batch int // batch is the step that made it done, or 0
}

// addedLine and the person is the name of the line that says who added them.
const addedLine = 1000

type countReader struct {
	joined, muted [4]bool
	following     [4]int    // -1 stopped, 0 undecided, 1 following
	read          [4][2]int // channel, thread
	items         map[int]countItem
	done          map[int]int // the step that marked a row as done, by the message it showed
	cleared       int         // the step that marked all as done, until it's taken back
	removed       bool
}

type countModel struct {
	people   [4]countReader
	archived [4]bool
	posts    map[int]countPost
	order    []int
	step     int
	ticket   int // 0 open, 1 assigned, 2 finished
}

func newCounts() *countModel {
	m := &countModel{posts: map[int]countPost{}}
	for i := range m.people {
		m.people[i] = countReader{joined: [4]bool{true, true, true, true}, items: map[int]countItem{}, done: map[int]int{}}
	}
	for room := range 4 {
		m.apply(countAction{"write", 0, room, room + 1, 0})
	}
	return m
}

func (m *countModel) apply(x countAction) {
	u, h, n := x.who, x.room, x.msg
	p := &m.people[u]
	m.step++
	switch x.verb {
	case "write", "reply", "mention", "everyone":
		reply := x.verb == "reply"
		m.posts[n] = countPost{room: h, author: u, target: x.target, reply: reply, everyone: x.verb == "everyone"}
		m.order = append(m.order, n)
		for i := range m.people {
			q := &m.people[i]
			if !q.joined[h] && h == privateRoom {
				continue
			}
			named := x.target != 0 && i == x.target
			if reply && i == u && q.following[h] != 1 {
				// A reply resumes following from now, without clearing inbox items.
				q.read[h][1] = len(m.order)
				q.following[h] = 1
			}
			if reply && (i == 0 || h == conversation || named) && q.following[h] == 0 {
				q.read[h][1] = len(m.order) - 1
				q.following[h] = 1
			}
			if i == u {
				continue
			}
			var kind string
			switch {
			case named || x.verb == "everyone" && q.joined[h] && !q.muted[h]:
				kind = "mention"
			case reply && q.following[h] == 1:
				kind = "reply"
			case !reply && h == conversation:
				kind = "direct"
			}
			if kind != "" {
				q.items[n] = countItem{kind, h, n, 0}
			}
		}
	case "edit in", "edit out":
		post := m.posts[n]
		post.target = 0
		if x.verb == "edit in" {
			post.target = x.target
		}
		m.posts[n] = post
		for i := range m.people {
			// What is done stays done, also if the mention went and comes back. An open one goes with the name,
			// because this post has no other reason to be in the inbox.
			if q := &m.people[i]; q.items[n].batch == 0 {
				delete(q.items, n)
				if i != 0 && i == post.target {
					q.items[n] = countItem{"mention", h, n, 0}
				}
			}
		}
	case "delete":
		post := m.posts[n]
		post.deleted = true
		m.posts[n] = post
		for _, q := range m.people {
			delete(q.items, n)
		}
	case "read", "read thread":
		thread := 0
		if x.verb == "read thread" {
			thread = 1
		}
		through := slices.Index(m.order, n) + 1
		p.read[h][thread] = max(p.read[h][thread], through)
		for _, k := range m.order[:through] {
			item := p.items[k]
			if item.room == h && item.batch == 0 && (thread == 1 && item.kind == "reply" || thread == 0 && item.kind == "direct") {
				item.batch = m.step
				p.items[k] = item
			}
		}
	case "done", "undo", "clear", "unclear":
		row, batch := m.rowOf(p.items[n]), p.done[n]
		switch x.verb {
		case "done":
			p.done[n] = m.step
		case "clear":
			p.cleared = m.step
		case "unclear":
			batch, p.cleared = p.cleared, 0
		}
		for k, item := range p.items {
			switch {
			case x.verb == "done" && item.batch == 0 && m.rowOf(item) == row, x.verb == "clear" && item.batch == 0:
				item.batch = m.step
			case (x.verb == "undo" || x.verb == "unclear") && item.batch == batch:
				item.batch = 0
			}
			p.items[k] = item
		}
	case "mute", "unmute":
		p.muted[h] = x.verb == "mute"
	case "follow":
		if p.following[h] != 1 {
			p.read[h][1] = len(m.order)
		}
		p.following[h] = 1
	case "stop":
		p.following[h] = -1
	case "leave", "remove":
		p.joined[h], p.muted[h] = false, false
		for k, item := range p.items {
			if item.room != h {
				continue
			}
			if h == privateRoom {
				delete(p.items, k)
			} else if item.kind == "reply" && item.batch == 0 {
				item.batch = m.step
				p.items[k] = item
			}
		}
		// Public threads remain visible after leaving, including their unread marks.
		if h == privateRoom {
			p.following[h] = 0
			p.removed = true
			p.items[-1] = countItem{kind: "channel_removed"}
		}
	case "join", "add":
		p.joined[h] = true
		p.read[h][0] = len(m.order)
		if x.verb == "add" {
			// The rules don't say whether "Ana added Eli" is new. Today it is, for everyone but Ana.
			m.posts[addedLine+u] = countPost{room: h}
			m.order = append(m.order, addedLine+u)
		}
	// Archiving hides unread places but leaves existing inbox items open.
	case "archive", "restore":
		m.archived[h] = x.verb == "archive"
	case "assign":
		m.ticket = 1
		p.items[-2] = countItem{kind: "ticket_assigned"}
	case "finish":
		m.ticket = 2
		// Finishing settles the assignment and tells the creator.
		for _, q := range m.people {
			if item, ok := q.items[-2]; ok && item.batch == 0 {
				item.batch = m.step
				q.items[-2] = item
			}
		}
		m.people[0].items[-3] = countItem{kind: "ticket_finished"}
	default:
		panic(x.verb)
	}
}

type countRange struct{ first, last, mention int }
type countPlace struct{ room, thread int }

func (m *countModel) unread(u int) map[countPlace]countRange {
	out := map[countPlace]countRange{}
	p := m.people[u]
	for i, n := range m.order {
		post := m.posts[n]
		h := post.room
		if post.deleted || post.author == u || m.archived[h] {
			continue
		}
		// The server sends muted ranges too. The page hides "New", but keeps "@".
		place := countPlace{h, 0}
		if post.reply {
			if p.following[h] != 1 {
				continue
			}
			place.thread = 1
		} else if !p.joined[h] {
			continue
		}
		if i < p.read[h][place.thread] {
			continue
		}
		span := out[place]
		if span.first == 0 {
			span.first = n
		}
		span.last = n
		if item := p.items[n]; item.kind == "mention" && item.batch == 0 {
			span.mention = n
		}
		out[place] = span
	}
	return out
}

type countRow struct{ items, mentions int }

// rowOf names the row of an item. The mentions and replies of one thread share a row.
func (m *countModel) rowOf(item countItem) string {
	if item.kind != "mention" && item.kind != "reply" {
		return item.kind
	}
	root := item.msg
	if m.posts[root].reply {
		root = item.room + 1
	}
	return fmt.Sprint("thread ", root)
}

func (m *countModel) rows(u int) map[string]countRow {
	out := map[string]countRow{}
	for _, item := range m.people[u].items {
		if item.batch != 0 {
			continue
		}
		key := m.rowOf(item)
		row := out[key]
		row.items++
		if item.kind == "mention" {
			row.mentions++
		}
		out[key] = row
	}
	return out
}

// Everything that somebody can do has to come up, or the comparison with the server says little.
func TestCountSequences(t *testing.T) {
	seen := map[string]bool{}
	for seed := range uint64(100) {
		row := countActions(seed, 40)
		if !possibleCounts(row) || !slices.Equal(row, countActions(seed, 40)) {
			t.Fatalf("seed %d changed", seed)
		}
		for _, x := range row {
			seen[x.verb] = true
		}
	}
	for _, verb := range countVerbs {
		if !seen[verb] {
			t.Errorf("nobody ever does %q", verb)
		}
	}
}

func possibleCounts(row []countAction) bool {
	m := newCounts()
	for _, x := range row {
		if !m.can(x) {
			return false
		}
		m.apply(x)
	}
	return true
}

func TestCountModelReplyAfterStopping(t *testing.T) {
	m := newCounts()
	m.apply(countAction{"stop", 1, 0, 1, 0})
	m.apply(countAction{"reply", 2, 0, 5, 1})
	m.apply(countAction{"reply", 1, 0, 6, 0})
	if _, ok := m.unread(1)[countPlace{0, 1}]; ok {
		t.Fatal("resuming a thread brought back earlier replies")
	}
	if m.rows(1)["thread 1"].mentions != 1 {
		t.Fatal("resuming a thread lost the mention")
	}
}

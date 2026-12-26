package messages_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/members"
	"workbench/internal/workspaces"
)

// person adds someone to the workspace.
func (s setup) person(t *testing.T, name string) (id string) {
	t.Helper()
	must(t, s.pool.QueryRow(t.Context(), "INSERT INTO users (name, email, password_hash) VALUES ($1, $1 || '@example.com', '-') RETURNING id::text", name).Scan(&id))
	s.comeBack(t, id)
	return id
}

func (s setup) comeBack(t *testing.T, person string) {
	t.Helper()
	places := workspaces.New(s.pool, s.log)
	_, code, err := places.Invite(t.Context(), workspaces.Workspace{ID: s.acme}, s.ana, "")
	must(t, err)
	_, err = places.Join(t.Context(), code, person)
	must(t, err)
}

func (s setup) goAway(t *testing.T, person string) {
	t.Helper()
	must(t, workspaces.New(s.pool, s.log).Remove(t.Context(), workspaces.Workspace{ID: s.acme}, s.ana, person))
}

// direct starts a conversation. The others in the test helpers work in s.general, so the result is
// a setup in which that is the conversation.
func (s setup) direct(t *testing.T, person string, with ...string) setup {
	t.Helper()
	started, err := s.channels.StartDirect(t.Context(), s.acme, person, with)
	if err != nil || started.ID == "" {
		t.Fatal(started, err)
	}
	s.general = started.ID
	return s
}

// talks describes the conversations in a person's list, such as "ana, bo sam closed".
func (s setup) talks(t *testing.T, person string) string {
	t.Helper()
	list, err := s.channels.ListDirect(t.Context(), s.acme, person)
	must(t, err)
	var all []string
	for _, one := range list {
		var words []string
		for _, other := range one.People {
			words = append(words, other.Name)
		}
		if one.Closed {
			words = append(words, "closed")
		}
		if one.LastAt == nil {
			t.Error("a conversation in the list has no message")
		}
		all = append(all, strings.Join(words, " "))
	}
	return strings.Join(all, ", ")
}

func (s setup) wantTalks(t *testing.T, person, want string) {
	t.Helper()
	if got := s.talks(t, person); got != want {
		t.Errorf("conversations: %q, want %q", got, want)
	}
}

func TestWhoIsInAConversation(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sam := s.person(t, "sam")
	gone := s.person(t, "gone")
	s.goAway(t, gone)
	two, three := s.direct(t, s.ana, s.bo), s.direct(t, s.ana, sam, s.bo)
	if two.general == three.general {
		t.Error("Sam got into the conversation of the other two")
	}
	for name, same := range map[string]setup{
		"again": s.direct(t, s.ana, s.bo), "from the other side": s.direct(t, s.bo, s.ana),
		"with repeats and herself": s.direct(t, s.ana, s.bo, strings.ToUpper(s.bo), s.ana),
	} {
		if same.general != two.general {
			t.Errorf("%s: another conversation", name)
		}
	}
	if s.direct(t, sam, s.bo, s.ana).general != three.general {
		t.Error("another order gives another conversation")
	}

	// Opening one tells nobody. Only a message does.
	for _, person := range []string{s.ana, s.bo, sam} {
		s.wantTalks(t, person, "")
	}
	two.send(t, s.ana, 1, "hi")
	three.send(t, sam, 2, "hi all")
	s.wantTalks(t, s.ana, "bo sam, bo") // the newest first, without herself
	s.wantTalks(t, sam, "ana bo")
	two.send(t, s.bo, 3, "hi")
	s.wantTalks(t, s.ana, "bo, bo sam")
	three.reply(t, s.bo, 2, 4, "only in the thread") // the conversation itself has nothing new
	s.wantTalks(t, s.ana, "bo, bo sam")
	three.send(t, s.ana, 5, "last")
	s.wantTalks(t, s.ana, "bo sam, bo")

	// The list of channels doesn't have them.
	list, err := s.channels.List(t.Context(), s.acme, s.ana)
	if err != nil || len(list) != 1 {
		t.Errorf("%+v %v", list, err)
	}
	if people, err := s.channels.People(t.Context(), s.acme, three.general, sam); err != nil || len(people) != 3 {
		t.Errorf("%+v %v", people, err)
	}

	var many []string
	for n := range 8 {
		many = append(many, s.person(t, fmt.Sprintf("p%d", n)))
	}
	s.direct(t, s.ana, many[:7]...)
	for name, tt := range map[string]struct {
		with []string
		want error
	}{
		"nobody":           {nil, channels.ErrGroupSize},
		"herself":          {[]string{s.ana}, channels.ErrGroupSize},
		"nine":             {many, channels.ErrGroupSize},
		"removed":          {[]string{gone}, channels.ErrNoSuchPerson},
		"one of them gone": {[]string{s.bo, gone}, channels.ErrNoSuchPerson},
		"other workspace":  {[]string{s.cy}, channels.ErrNoSuchPerson},
		"nonsense":         {[]string{"x"}, channels.ErrNoSuchPerson},
		"half nonsense":    {[]string{s.bo, ""}, channels.ErrNoSuchPerson},
	} {
		if _, err := s.channels.StartDirect(t.Context(), s.acme, s.ana, tt.with); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
	if _, err := s.channels.StartDirect(t.Context(), s.acme, s.cy, []string{s.ana}); !errors.Is(err, members.ErrNotFound) {
		t.Errorf("from outside the workspace: %v", err)
	}
}

// Everyone starts the same conversations at the same moment, and writes in them.
func TestAStormOfFirstMessages(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	everyone := []string{s.ana, s.bo, s.person(t, "sam"), s.person(t, "kim")}
	for round := range 8 {
		group := everyone[:2+round%3] // two, three or four people
		var found sync.Map
		var all sync.WaitGroup
		start := make(chan struct{})
		for i := range 16 {
			all.Go(func() {
				<-start
				me := group[i%len(group)]
				started, err := s.channels.StartDirect(t.Context(), s.acme, me, group)
				if err != nil {
					t.Error(err)
					return
				}
				found.Store(started.ID, true)
				if _, err := s.Send(t.Context(), s.acme, started.ID, me, id(1000*(round+1)+i), "hi"); err != nil {
					t.Error(err)
				}
			})
		}
		close(start)
		all.Wait()
		ids := 0
		found.Range(func(any, any) bool { ids++; return true })
		if ids != 1 {
			t.Errorf("round %d: %d conversations", round, ids)
		}
	}
	var talks, people, sent int
	must(t, s.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM channels WHERE direct_key IS NOT NULL),
		(SELECT count(*) FROM channel_members JOIN channels AS c ON c.id = channel_id WHERE c.direct_key IS NOT NULL),
		(SELECT count(*) FROM messages WHERE NOT notice)`).Scan(&talks, &people, &sent))
	if talks != 3 || people != 2+3+4 || sent != 8*16 {
		t.Errorf("%d conversations, %d people, %d messages", talks, people, sent)
	}
}

// Bo starts it a moment before Ana, and something goes wrong for him. Then Ana's must work.
func TestStartingWaitsForTheOther(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	key := s.ana + "," + s.bo
	if s.bo < s.ana {
		key = s.bo + "," + s.ana
	}
	bos := s.begin(t, "INSERT INTO channels (workspace_id, name, private, direct_key) VALUES ('"+s.acme+"', '', true, '"+key+"')")
	s.mustWait(t, func() error {
		started, err := s.channels.StartDirect(t.Context(), s.acme, s.ana, []string{s.bo})
		if len(started.People) != 1 || started.People[0].Name != "bo" {
			t.Errorf("%+v", started)
		}
		return err
	}, func() error { return bos.Rollback(t.Context()) })
}

// Like TestSomeoneNewAddsWhoIsBeingRemoved: Dee starts a conversation with Bo.
func TestSomeoneNewWritesToWhoIsBeingRemoved(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	err := s.whileBoIsRemoved(t, func(dee string) error {
		_, err := s.channels.StartDirect(t.Context(), s.acme, dee, []string{s.bo})
		return err
	})
	if !errors.Is(err, channels.ErrNoSuchPerson) {
		t.Errorf("err=%v, want ErrNoSuchPerson", err)
	}
}

// Ana and Bo start a conversation with each other, and neither may wait for the other forever.
func TestTwoPeopleStartWithEachOther(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.bothWait(t, func(person, other string) error {
		_, err := s.channels.StartDirect(t.Context(), s.acme, person, []string{other})
		return err
	})
}

// What works in a private channel works here too.
func TestAConversationIsLikeAPrivateChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sam := s.person(t, "sam")
	d := s.direct(t, s.ana, s.bo)
	d.wantInbox(t, s.bo, "")
	first := d.send(t, s.ana, 1, "one")
	d.wantInbox(t, s.bo, "direct 1")
	d.wantInbox(t, s.ana, "")
	d.wantInbox(t, sam, "")
	d.wantNews(t, s.bo, "# one-one")
	d.send(t, s.ana, 1, "one") // again, after a lost answer
	d.wantInbox(t, s.bo, "direct 1")

	// One item for each message, whatever it is.
	if sent := d.send(t, s.ana, 2, at(s.bo)+atChannel+at(sam)); names(sent.Unreached) != "sam" {
		t.Errorf("unreached: %v", sent.Unreached)
	}
	d.wantInbox(t, s.bo, "mention 2, direct 1")
	d.wantInbox(t, sam, "")
	d.react(t, s.bo, 1, "👍")
	d.reply(t, s.bo, 1, 3, "in the thread")
	d.wantInbox(t, s.ana, "reply 3")
	d.reply(t, s.ana, 1, 4, "in the thread too")
	d.wantInbox(t, s.bo, "reply 4, mention 2, direct 1")
	both, err := s.SendReply(t.Context(), s.acme, d.general, s.ana, id(1), id(5), "in both", true)
	must(t, err)
	d.wantInbox(t, s.bo, "direct 5, reply 4, mention 2")

	// Reading ends what was read, but not a mention, and not what is only in the thread.
	d.read(t, s.bo, d.general, "", first.Number)
	d.wantInbox(t, s.bo, "direct 5, reply 4, mention 2")
	d.read(t, s.bo, d.general, id(1), both.Number)
	d.wantInbox(t, s.bo, "mention 2")
	last := d.send(t, s.ana, 6, "six")
	d.reply(t, s.ana, 1, 7, "seven")
	d.read(t, s.bo, d.general, "", last.Number+10)
	d.wantInbox(t, s.bo, "reply 7, mention 2")

	// Editing
	d.edit(t, s.ana, 2, "nobody")
	d.wantInbox(t, s.bo, "reply 7, direct 2")
	d.edit(t, s.ana, 2, at(s.bo))
	d.wantInbox(t, s.bo, "mention 2, reply 7")
	d.edit(t, s.ana, 7, at(s.bo))
	d.edit(t, s.ana, 7, "seven")
	d.wantInbox(t, s.bo, "reply 7, mention 2")
	d.remove(t, 7)
	d.remove(t, 2)
	d.wantInbox(t, s.bo, "")
	d.send(t, s.ana, 8, "eight")
	d.remove(t, 8)
	d.wantInbox(t, s.bo, "")

	// Reading an ordinary channel changes nothing here.
	here := d.send(t, s.ana, 9, "nine")
	s.read(t, s.bo, s.general, "", here.Number)
	d.wantInbox(t, s.bo, "direct 9")
}

// Sam is an owner, and still learns nothing. The answers are those for a conversation that doesn't exist.
// What is written in a thread there is for everyone in the conversation, until they stop following it.
func TestRepliesInAConversationReachEveryone(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sam := s.person(t, "sam")
	d := s.direct(t, s.ana, s.bo, sam)
	d.send(t, s.ana, 1, "one")
	d.clear(t, s.bo)
	d.clear(t, sam)
	d.reply(t, s.bo, 1, 2, "two")
	d.wantInbox(t, s.ana, "reply 2")
	d.wantInbox(t, sam, "reply 2")
	d.wantInbox(t, s.bo, "")
	d.clear(t, sam)
	must(t, s.Follow(t.Context(), s.acme, d.general, id(1), sam, false))
	d.reply(t, s.ana, 1, 3, "three")
	d.wantInbox(t, s.bo, "reply 3")
	d.wantInbox(t, sam, "")

	// In a channel, it stays with those who follow the thread.
	s.send(t, s.ana, 4, "four")
	s.reply(t, s.bo, 4, 5, "five")
	s.wantInbox(t, sam, "")
}

func TestOthersDoNotFindAConversation(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sam := s.person(t, "sam")
	_, err := s.pool.Exec(t.Context(), "UPDATE members SET role = 'owner'")
	must(t, err)
	d := s.direct(t, s.ana, s.bo)
	d.send(t, s.ana, 1, at(sam))
	d.wantInbox(t, sam, "")
	d.wantTalks(t, sam, "")
	d.wantNews(t, sam, "")
	_, err1 := s.List(t.Context(), s.acme, d.general, sam, 0)
	_, err2 := s.Send(t.Context(), s.acme, d.general, sam, id(2), "x")
	_, err3 := s.channels.People(t.Context(), s.acme, d.general, sam)
	_, err4 := s.channels.Rename(t.Context(), s.acme, d.general, sam, "x")
	err5 := s.AddPerson(t.Context(), s.acme, d.general, sam, sam)
	for i, err := range []error{err1, err2, err3, err4, err5} {
		if !errors.Is(err, channels.ErrNotFound) {
			t.Errorf("%d: %v", i+1, err)
		}
	}
}

// Everything that is only for channels refuses a conversation, also from its own people. Other packages
// find a channel with Find and LockPlace, so a conversation can't become the home of a project.
func TestAConversationIsNoChannel(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sam := s.person(t, "sam")
	d := s.direct(t, s.ana, s.bo)
	d.send(t, s.ana, 1, "hi")
	ctx, c := t.Context(), s.channels
	for name, do := range map[string]func() error{
		"rename":  func() error { _, err := c.Rename(ctx, s.acme, d.general, s.ana, "x"); return err },
		"join":    func() error { _, err := c.Join(ctx, s.acme, d.general, s.ana); return err },
		"leave":   func() error { _, err := c.Leave(ctx, s.acme, d.general, s.ana); return err },
		"archive": func() error { _, err := c.Archive(ctx, s.acme, d.general, s.ana); return err },
		"restore": func() error { _, err := c.Restore(ctx, s.acme, d.general, s.ana); return err },
		"private": func() error { _, err := c.MakePrivate(ctx, s.acme, d.general, s.ana); return err },
		"add":     func() error { return s.AddPerson(ctx, s.acme, d.general, s.ana, sam) },
		"remove":  func() error { return c.RemovePerson(ctx, s.acme, d.general, s.ana, s.bo) },
		"notice":  func() error { return s.notice(t, s.ana, d.general, "", "Ana created APP-1") },
		"thread":  func() error { return s.notice(t, s.ana, d.general, id(1), "Ana created APP-1") },
		"find": func() error {
			return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				_, err := channels.Find(ctx, tx, s.acme, d.general, s.ana, channels.NoLock)
				return err
			})
		},
	} {
		if err := do(); !errors.Is(err, channels.ErrDirect) {
			t.Errorf("%s: %v", name, err)
		}
	}
	d.wantTalks(t, s.ana, "bo")
}

// When someone is removed, the others can still read the conversation, but nobody can write. So
// nothing is said behind the person's back, and they can safely read on when they return.
func TestSomeoneInAConversationGoesAndReturns(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	sam := s.person(t, "sam")
	d, other := s.direct(t, s.ana, s.bo, sam), s.direct(t, s.ana, sam)
	d.send(t, s.ana, 1, "one")
	d.reply(t, sam, 1, 2, "two")
	d.send(t, s.bo, 3, "three")
	d.reply(t, s.ana, 1, 4, at(s.bo))
	other.send(t, s.ana, 5, "without Bo")
	before := d.news(t, s.bo)
	if !strings.Contains(before, "# one-one") || !strings.Contains(before, "thread 1") {
		t.Fatalf("this proves nothing: %q", before)
	}
	s.goAway(t, s.bo)

	s.wantTalks(t, s.ana, "sam, bo sam closed") // his name stays
	d.wantNews(t, sam, "# one-three, # without Bo-without Bo, thread 1 "+at(s.bo)+"-"+at(s.bo))
	if got := d.list(t, 0).Messages; len(got) != 2 {
		t.Errorf("%d messages", len(got))
	}
	_, err1 := s.Send(t.Context(), s.acme, d.general, s.ana, id(6), "behind his back")
	_, err2 := s.SendReply(t.Context(), s.acme, d.general, s.ana, id(1), id(6), "behind his back", false)
	_, err3 := s.Edit(t.Context(), s.acme, d.general, id(1), s.ana, "changed")
	err4 := s.Delete(t.Context(), s.acme, d.general, id(1), s.ana)
	err5 := s.React(t.Context(), s.acme, d.general, id(1), s.ana, "👍", true)
	for i, err := range []error{err1, err2, err3, err4, err5} {
		if !errors.Is(err, channels.ErrClosed) {
			t.Errorf("%d: %v", i+1, err)
		}
	}
	if sent, err := s.Send(t.Context(), s.acme, d.general, s.ana, id(1), "one"); err != nil || sent.Text != "one" {
		t.Errorf("a repeated send must still get its answer: %+v %v", sent, err)
	}
	other.send(t, sam, 7, "the others go on")
	if _, err := s.channels.StartDirect(t.Context(), s.acme, s.ana, []string{s.bo, sam}); !errors.Is(err, channels.ErrNoSuchPerson) {
		t.Errorf("start with someone who is away: %v", err)
	}

	s.comeBack(t, s.bo)
	s.wantTalks(t, s.bo, "ana sam")
	d.wantInbox(t, s.bo, "")                                       // as for everyone who returns
	d.wantNews(t, s.bo, strings.TrimSuffix(before, " @"+at(s.bo))) // it doesn't wait in the inbox any more
	if s.direct(t, s.bo, s.ana, sam).general != d.general {
		t.Error("he got another conversation")
	}
	d.send(t, s.ana, 8, "welcome back")
	d.wantInbox(t, s.bo, "direct 8")
}

// Bo is being removed at the very moment when Ana writes to him, or starts to.
func TestRemovingAndWritingTakeTurns(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		do   func(s setup, talk string) error
		want error
	}{
		"send": {func(s setup, talk string) error {
			_, err := s.Send(t.Context(), s.acme, talk, s.ana, id(1), "x")
			return err
		}, channels.ErrClosed},
		"start": {func(s setup, _ string) error {
			_, err := s.channels.StartDirect(t.Context(), s.acme, s.ana, []string{s.bo})
			return err
		}, channels.ErrNoSuchPerson},
	} {
		t.Run(name, func(t *testing.T) {
			s := setUp(t)
			talk := ""
			if name == "send" {
				talk = s.direct(t, s.ana, s.bo).general
			}
			removing := s.begin(t, "SELECT 1 FROM members WHERE removed_at IS NULL ORDER BY user_id FOR NO KEY UPDATE",
				"UPDATE members SET removed_at = now() WHERE user_id = '"+s.bo+"'")
			var got error
			s.mustWait(t, func() error { got = tt.do(s, talk); return nil }, func() error { return removing.Commit(t.Context()) })
			if !errors.Is(got, tt.want) {
				t.Errorf("%v, want %v", got, tt.want)
			}
		})
	}
}

// visible_channels itself keeps out whoever was removed from the workspace. So a request that forgets
// to check that first still shows nothing private. Their place in the conversation waits for them.
func TestTheRuleKeepsOutWhoeverWasRemoved(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	d := s.direct(t, s.ana, s.bo)
	secret, err := s.channels.CreatePrivate(t.Context(), s.acme, s.bo, "secret")
	must(t, err)
	want := func(person string, conversation, private, general bool) {
		t.Helper()
		var got [3]bool
		for i, channel := range []string{d.general, secret.ID, s.general} {
			must(t, s.pool.QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM visible_channels($1, $2) WHERE channel_id = $3)", s.acme, person, channel).Scan(&got[i]))
		}
		if got != [3]bool{conversation, private, general} {
			t.Errorf("sees the conversation, the private channel, #general: %v", got)
		}
	}
	want(s.bo, true, true, true)
	want(s.cy, false, false, true) // never belonged here. The check for the workspace is before this
	s.goAway(t, s.bo)
	want(s.bo, false, false, true)
	want(s.ana, true, false, true)
	// Also if a place in an ordinary private channel was left behind by a mistake.
	_, err = s.pool.Exec(t.Context(), "INSERT INTO channel_members (workspace_id, channel_id, user_id) VALUES ($1, $2, $3)", s.acme, secret.ID, s.bo)
	must(t, err)
	want(s.bo, false, false, true)
	_, err = s.pool.Exec(t.Context(), "DELETE FROM channel_members WHERE channel_id = $1", secret.ID)
	must(t, err)
	s.comeBack(t, s.bo)
	want(s.bo, true, false, true)

	// Belonging to another workspace doesn't help.
	_, err = s.pool.Exec(t.Context(), "INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member')", s.other, s.bo)
	must(t, err)
	s.goAway(t, s.bo)
	want(s.bo, false, false, true)
}

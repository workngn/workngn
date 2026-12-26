package answers_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/agents"
	"workbench/internal/answers"
	"workbench/internal/channels"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/messages"
	"workbench/internal/projects"
	"workbench/internal/unread"
	"workbench/internal/workspaces"
)

// world has a workspace with Ana, who owns it, Bo and Cy. Bo has a laptop with an agent, Claude, that Ana
// may use too. The private channel "app" has Ana and Bo in it, and is the home of the project APP. Bo has
// switched answers on for it.
type world struct {
	*answers.Service
	t                 *testing.T
	pool              *pgxpool.Pool
	messages          *messages.Service
	channels          *channels.Service
	agents            *agents.Service
	acme, ana, bo, cy string
	room, app, claude string
	laptop            computers.Known
	general           string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	t.Parallel()
	address := dbtest.Ready(t, database.Migrate)
	pool, err := database.Open(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log, people := events.New(pool), accounts.New(pool, true)
	w := &world{t: t, pool: pool, Service: answers.New(pool, log), messages: messages.New(pool, log), channels: channels.New(pool, log),
		agents: agents.New(pool, log, computers.New(pool, log, people))}
	for name, id := range map[string]*string{"Ana": &w.ana, "Bo": &w.bo, "Cy": &w.cy} {
		account, _, err := people.SignUp(t.Context(), name, strings.ToLower(name)+"@example.com", "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		*id = account.ID
	}
	acme, err := workspaces.New(pool, log).Create(t.Context(), w.ana, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	w.acme = acme.ID
	w.exec("INSERT INTO members (workspace_id, user_id, role) VALUES ($1, $2, 'member'), ($1, $3, 'member')", w.acme, w.bo, w.cy)
	w.general = w.text("SELECT id::text FROM channels WHERE workspace_id = $1", w.acme)
	room, err := w.channels.CreatePrivate(t.Context(), w.acme, w.ana, "app")
	if err != nil {
		t.Fatal(err)
	}
	w.room = room.ID
	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.ana, w.bo))
	w.app = w.project("APP", w.room)
	w.laptop = computers.Known{WorkspaceID: w.acme, ID: w.text(`
		INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
		VALUES ($1, $2, 'Laptop', 'macOS', '1', uuid_send(gen_random_uuid())) RETURNING id::text`, w.acme, w.bo)}
	claude, err := w.agents.Create(t.Context(), w.acme, w.bo, agents.Details{ID: w.id(), Name: "Claude", Instructions: "Be kind.", ComputerID: w.laptop.ID})
	if err != nil {
		t.Fatal(err)
	}
	w.claude = claude.ID
	if _, err := w.agents.Share(t.Context(), w.acme, w.bo, w.claude, w.ana); err != nil {
		t.Fatal(err)
	}
	w.approve(w.app, true)
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	_, err := w.pool.Exec(context.Background(), sql, args...)
	w.must(err)
}

func (w *world) text(sql string, args ...any) (text string) {
	w.t.Helper()
	w.must(w.pool.QueryRow(context.Background(), sql, args...).Scan(&text))
	return text
}

func (w *world) id() string { return w.text("SELECT gen_random_uuid()::text") }

func (w *world) project(prefix, home string) string {
	w.t.Helper()
	made, err := projects.New(w.pool, events.New(w.pool)).Create(w.t.Context(), w.acme, w.ana, w.id(), prefix, prefix, home)
	w.must(err)
	return made.ID
}

func (w *world) approve(projectID string, answers bool) {
	w.t.Helper()
	w.exec(`INSERT INTO approved_folders (computer_id, workspace_id, project_id, approval_id, folder, answers)
		VALUES ($1, $2, $3, gen_random_uuid(), 'app', $4)
		ON CONFLICT (computer_id, project_id) DO UPDATE SET answers = $4, removed_at = NULL`, w.laptop.ID, w.acme, projectID, answers)
}

func (w *world) claudeFor() answers.Ask {
	return answers.Ask{AgentID: w.claude, ProjectID: w.app, ComputerID: w.laptop.ID}
}

// say sends an ordinary message. With a thread, it's a reply.
func (w *world) say(personID, threadID, text string) string {
	w.t.Helper()
	id := w.id()
	var err error
	if threadID == "" {
		_, err = w.messages.Send(w.t.Context(), w.acme, w.room, personID, id, text)
	} else {
		_, err = w.messages.SendReply(w.t.Context(), w.acme, w.room, personID, threadID, id, text, false)
	}
	w.must(err)
	return id
}

func (w *world) mention() string { return "<@agent:" + w.claude + ">" }

func (w *world) tryAsk(personID, channelID, threadID string, ask answers.Ask) (messages.Message, error) {
	w.t.Helper()
	text := w.mention() + " where do we check the email?"
	if threadID == "" {
		return w.messages.SendWith(w.t.Context(), w.acme, channelID, personID, w.id(), text, w.Asking(w.acme, personID, ask))
	}
	return w.messages.SendReplyWith(w.t.Context(), w.acme, channelID, personID, threadID, w.id(), text, false, w.Asking(w.acme, personID, ask))
}

// ask lets Ana ask Claude, and returns her message.
func (w *world) ask(threadID string) messages.Message {
	w.t.Helper()
	sent, err := w.tryAsk(w.ana, w.room, threadID, w.claudeFor())
	w.must(err)
	return sent
}

func (w *world) take() *answers.Question {
	w.t.Helper()
	question, err := w.Take(w.t.Context(), w.laptop, []string{w.app})
	w.must(err)
	return question
}

// taken lets Ana ask and the laptop take the question.
func (w *world) taken() (sent messages.Message, question *answers.Question) {
	w.t.Helper()
	sent = w.ask("")
	if question = w.take(); question == nil {
		w.t.Fatal("the laptop got no question")
	}
	return sent, question
}

var good = answers.Result{Answered: true, Text: "In login.go, line 41.", Branch: "main", Commit: "3f2a91c", Cost: 0.05, CostKnown: true}

func (w *world) end(id string, result answers.Result) {
	w.t.Helper()
	w.must(w.End(w.t.Context(), w.laptop, id, result))
}

func (w *world) replies(personID, firstID string) messages.Thread {
	w.t.Helper()
	thread, err := w.messages.Replies(w.t.Context(), w.acme, w.room, personID, firstID, 0)
	w.must(err)
	return thread
}

// nothing checks that no answer was posted anywhere, and why. The words must not stay anywhere either.
func (w *world) nothing(when, reason string) {
	w.t.Helper()
	if n := w.text("SELECT count(*)::text FROM messages WHERE answer_id IS NOT NULL OR text LIKE '%login.go%'"); n != "0" {
		w.t.Errorf("%s: %s answers were posted", when, n)
	}
	if got := w.text("SELECT state || ' ' || reason FROM agent_answers ORDER BY ended_at DESC NULLS LAST LIMIT 1"); got != "failed "+reason {
		w.t.Errorf("%s: %q, want failed %s", when, got, reason)
	}
}

func TestAnAnswer(t *testing.T) {
	w := newWorld(t)
	sent := w.ask("")
	if a := sent.Asked; a == nil || a.State != "waiting" || a.AgentName != "Claude" || len(sent.Unreached) != 0 {
		t.Fatalf("%+v", sent)
	}
	if hint, err := w.Hint(t.Context(), w.laptop); err != nil || hint == "" {
		t.Errorf("the computer hears nothing: %v", err)
	}
	question := w.take()
	if question == nil || question.ProjectID != w.app || question.Instructions != "Be kind." {
		t.Fatalf("%+v", question)
	}
	if len(question.Thread) != 1 || question.Thread[0].Author != "Ana" || question.Thread[0].Text != "@Claude where do we check the email?" {
		t.Errorf("%+v", question.Thread)
	}
	if got := w.replies(w.bo, sent.ID).First.Asked; got == nil || got.State != "working" {
		t.Errorf("%+v", got)
	}
	w.end(question.ID, good)
	w.end(question.ID, answers.Result{Answered: true, Text: "Something else"}) // only the first one counts

	thread := w.replies(w.bo, sent.ID)
	if len(thread.Messages) != 1 || thread.First.Asked.State != "answered" {
		t.Fatalf("%+v", thread)
	}
	got := thread.Messages[0]
	if a := got.Answer; got.Text != good.Text || !got.Notice || a == nil || a.AgentName != "Claude" || a.OwnerID != w.bo || a.Project != "APP" ||
		a.Branch != "main" || a.Commit != "3f2a91c" || a.Cost == nil || *a.Cost != 0.05 {
		t.Errorf("%+v %+v", got, a)
	}

	// Ana finds it in her inbox and as unread, although every message needs a person as its author.
	inbox, err := w.messages.Inbox(t.Context(), w.acme, w.ana, false, "")
	if err != nil || len(inbox.Items) != 2 || inbox.Items[0].MessageID != got.ID || inbox.Items[0].Kind != "reply" ||
		inbox.Items[1].Kind != "agent_sharing" { // from before: Bo shared Claude with her
		t.Errorf("%+v %v", inbox, err)
	}
	if n := w.unread(w.ana); n != 1 {
		t.Errorf("Ana has %d unread places", n)
	}
}

func (w *world) unread(personID string) int {
	w.t.Helper()
	places, err := unread.Load(w.t.Context(), w.pool, w.acme, personID)
	w.must(err)
	n := 0
	for _, place := range places {
		if place.ThreadID != "" {
			n++
		}
	}
	return n
}

// The agent gets the thread up to the question, with its own earlier answers, and nothing from elsewhere.
func TestWhatAnAgentGets(t *testing.T) {
	w := newWorld(t)
	secret := w.say(w.bo, "", "another thread")
	first := w.say(w.ana, "", "Login fails")
	w.say(w.bo, first, "For <@person:"+w.ana+"> too")
	comment := w.say(w.bo, first, "I looked at it")
	w.exec("UPDATE messages SET agent_id = $1 WHERE id = $2", w.claude, comment) // written in a run that Bo started
	gone := w.say(w.bo, first, "deleted")
	w.must(w.messages.Delete(t.Context(), w.acme, w.room, gone, w.bo))
	w.say(w.bo, secret, "a reply there")
	w.ask(first)
	w.say(w.bo, first, "after the question")
	question := w.take()
	w.end(question.ID, good)
	w.ask(first)
	question = w.take()
	var got []string
	for _, line := range question.Thread {
		got = append(got, line.Author+": "+line.Text)
	}
	want := "Ana: Login fails|Bo: For @Ana too|Claude (agent): I looked at it|Ana: @Claude where do we check the email?|Bo: after the question|Claude (agent): In login.go, line 41.|Ana: @Claude where do we check the email?"
	if strings.Join(got, "|") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, "|"), want)
	}
}

func TestALongThreadKeepsTheQuestion(t *testing.T) {
	w := newWorld(t)
	first := w.say(w.ana, "", "start")
	for range 6 {
		w.say(w.bo, first, strings.Repeat("x", 9_000))
	}
	w.ask(first)
	question := w.take()
	if n := len(question.Thread); n != 5 || question.LeftOut != 3 || !strings.HasSuffix(question.Thread[n-1].Text, "the email?") {
		t.Errorf("%d messages, %d left out", n, question.LeftOut)
	}
}

// Who can't ask, and why. Nothing is sent then, so the page can say why.
func TestWhoCanAsk(t *testing.T) {
	w := newWorld(t)
	open := w.project("OPEN", w.general)
	w.approve(open, true)
	for name, try := range map[string]struct {
		person, channel string
		ask             answers.Ask
		before, after   func()
		want            answers.Problem
	}{
		"someone who may not use the agent": {person: w.cy, channel: w.general, ask: answers.Ask{AgentID: w.claude, ProjectID: open, ComputerID: w.laptop.ID}, want: answers.NotAllowed},
		"another channel's project":         {ask: answers.Ask{AgentID: w.claude, ProjectID: open, ComputerID: w.laptop.ID}, want: answers.NoProject},
		"another computer":                  {ask: answers.Ask{AgentID: w.claude, ProjectID: w.app, ComputerID: w.id()}, want: answers.NoComputer},
		"answers are off":                   {before: func() { w.approve(w.app, false) }, after: func() { w.approve(w.app, true) }, want: answers.Off},
		"the approval was taken back": {before: func() { w.exec("UPDATE approved_folders SET removed_at = now()") },
			after: func() { w.exec("UPDATE approved_folders SET removed_at = NULL") }, want: answers.NoFolder},
		"the owner can't see the channel": {before: func() { w.must(w.channels.RemovePerson(t.Context(), w.acme, w.room, w.ana, w.bo)) },
			after: func() { w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.ana, w.bo)) }, want: answers.OwnerOutside},
	} {
		if try.person == "" {
			try.person = w.ana
		}
		if try.channel == "" {
			try.channel = w.room
		}
		if try.ask == (answers.Ask{}) {
			try.ask = w.claudeFor()
		}
		if try.before != nil {
			try.before()
		}
		_, err := w.tryAsk(try.person, try.channel, "", try.ask)
		var problem answers.Problem
		if !errors.As(err, &problem) || problem != try.want {
			t.Errorf("%s: err=%v, want %v", name, err, try.want)
		}
		if try.after != nil {
			try.after()
		}
	}
	if n := w.text("SELECT count(*)::text FROM messages WHERE NOT notice"); n != "0" {
		t.Errorf("%s messages were sent", n)
	}
	talk, err := w.channels.StartDirect(t.Context(), w.acme, w.ana, []string{w.bo})
	w.must(err)
	if _, err := w.tryAsk(w.ana, talk.ID, "", w.claudeFor()); err == nil {
		t.Error("asked in a direct message")
	}
}

// Only a new message whose sender agreed starts an answer. A name alone doesn't, and neither does an edit or an agent.
func TestWhatStartsNothing(t *testing.T) {
	w := newWorld(t)
	plain := w.say(w.ana, "", "Hello")
	w.say(w.ana, "", w.mention()+" typed by hand")
	if _, err := w.messages.Edit(t.Context(), w.acme, w.room, plain, w.ana, w.mention()+" now?"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.messages.SendWith(t.Context(), w.acme, w.room, w.ana, w.id(), "without its name", w.Asking(w.acme, w.ana, w.claudeFor())); err == nil {
		t.Error("nobody can see in the message that the agent was asked")
	}
	if question := w.take(); question != nil {
		t.Fatalf("%+v", question)
	}
	sent, question := w.taken()
	w.end(question.ID, answers.Result{Answered: true, Text: "Ask " + w.mention() + ", <@person:" + w.cy + "> or <@channel>"})
	if question := w.take(); question != nil {
		t.Errorf("an answer started another: %+v", question)
	}
	if got := w.replies(w.ana, sent.ID).Messages[0]; strings.Contains(got.Text, "<@") || len(got.Mentions) != 0 {
		t.Errorf("%+v", got)
	}
	if n := w.text("SELECT count(*)::text FROM inbox_items WHERE user_id <> $1", w.ana); n != "0" {
		t.Errorf("the names in an answer told %s people", n)
	}
}

// Sending again, because the first answer got lost, asks only once.
func TestAskingAgain(t *testing.T) {
	w := newWorld(t)
	id := w.id()
	for range 2 {
		if _, err := w.messages.SendWith(t.Context(), w.acme, w.room, w.ana, id, w.mention()+" why?", w.Asking(w.acme, w.ana, w.claudeFor())); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.text("SELECT count(*)::text FROM agent_answers"); n != "1" {
		t.Errorf("%s questions", n)
	}
}

func TestTaking(t *testing.T) {
	w := newWorld(t)
	w.ask("")
	w.ask("")
	first, err := w.Take(t.Context(), w.laptop, []string{w.app})
	if err != nil || first == nil {
		t.Fatal(first, err)
	}
	for _, projects := range [][]string{nil, {w.app}} {
		if again, err := w.Take(t.Context(), w.laptop, projects); err != nil || again == nil || again.ID != first.ID {
			t.Errorf("it isn't ended, so it comes again: %+v %v", again, err)
		}
	}
	other := computers.Known{WorkspaceID: w.acme, ID: w.text(`INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
		VALUES ($1, $2, 'Other', 'macOS', '1', uuid_send(gen_random_uuid())) RETURNING id::text`, w.acme, w.cy)}
	if got, err := w.Take(t.Context(), other, []string{w.app}); err != nil || got != nil {
		t.Errorf("another computer got a question: %+v %v", got, err)
	}
	if err := w.End(t.Context(), other, first.ID, good); !errors.Is(err, answers.ErrNotFound) {
		t.Errorf("another computer answered: %v", err)
	}
	w.end(first.ID, answers.Result{Reason: "day-limit"})
	w.nothing("the computer couldn't", "day-limit")
	if next := w.take(); next == nil || next.ID == first.ID {
		t.Errorf("the next one: %+v", next)
	}
}

// losses are what can happen between the question and the answer.
func (w *world) losses(sent messages.Message) map[string]struct {
	do     func()
	reason string
} {
	ctx := w.t.Context()
	return map[string]struct {
		do     func()
		reason string
	}{
		"Ana leaves the channel":   {func() { _, err := w.channels.Leave(ctx, w.acme, w.room, w.ana); w.must(err) }, "gone"},
		"Bo is taken out of it":    {func() { w.must(w.channels.RemovePerson(ctx, w.acme, w.room, w.ana, w.bo)) }, "owner-outside"},
		"the question is deleted":  {func() { w.must(w.messages.Delete(ctx, w.acme, w.room, sent.ID, w.ana)) }, "gone"},
		"the channel is archived":  {func() { _, err := w.channels.Archive(ctx, w.acme, w.room, w.ana); w.must(err) }, "gone"},
		"Bo takes the agent back":  {func() { _, err := w.agents.Unshare(ctx, w.acme, w.bo, w.claude, w.ana); w.must(err) }, "not-allowed"},
		"Bo switches it off":       {func() { w.approve(w.app, false) }, "off"},
		"Ana leaves the workspace": {func() { w.exec("UPDATE members SET removed_at = now() WHERE user_id = $1", w.ana) }, "gone"},
		"the project moves away":   {func() { w.exec("UPDATE projects SET home_channel_id = $1", w.general) }, "no-project"},
	}
}

// Before posting, the server asks again. The answer is thrown away, and its words are nowhere.
func TestAnswersThatAreThrownAway(t *testing.T) {
	t.Parallel()
	for name := range (&world{t: t}).losses(messages.Message{}) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			sent, question := w.taken()
			w.say(w.bo, sent.ID, "so the thread stays")
			loss := w.losses(sent)[name]
			loss.do()
			w.end(question.ID, good)
			w.nothing(name, loss.reason)
			if cost := w.text("SELECT cost::text FROM agent_answers"); cost != "0.05" {
				t.Errorf("the cost is %s", cost)
			}
		})
		t.Run(name+" before anyone took it", func(t *testing.T) {
			w := newWorld(t)
			sent := w.ask("")
			w.say(w.bo, sent.ID, "so the thread stays")
			loss := w.losses(sent)[name]
			loss.do()
			if question := w.take(); question != nil {
				t.Errorf("the computer got %+v", question)
			}
			w.must(w.Check(t.Context()))
			w.nothing(name, loss.reason)
		})
	}
}

// An agent whose answer nobody will see must not work on, because it costs money.
func TestWhatMustStop(t *testing.T) {
	t.Parallel()
	for name := range (&world{t: t}).losses(messages.Message{}) {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			sent, question := w.taken()
			w.say(w.bo, sent.ID, "so the thread stays")
			w.stops("at first", w.laptop, question.ID, false)
			loss := w.losses(sent)[name]
			loss.do()
			w.stops(name, w.laptop, question.ID, true)
			w.nothing(name, loss.reason) // people see at once why
			w.stops("asked again", w.laptop, question.ID, true)
			w.end(question.ID, answers.Result{Cost: 0.02, CostKnown: true})
			w.nothing("after the runner stopped", loss.reason)
			if cost := w.text("SELECT cost::text FROM agent_answers"); cost != "0.02" {
				t.Errorf("the cost is %s", cost)
			}
		})
	}
	t.Run("only for its own computer", func(t *testing.T) {
		w := newWorld(t)
		sent, question := w.taken()
		w.must(w.messages.Delete(t.Context(), w.acme, w.room, sent.ID, w.ana))
		w.stops("another computer", computers.Known{WorkspaceID: w.acme, ID: w.id()}, question.ID, true)
		if state := w.text("SELECT state FROM agent_answers"); state != "working" {
			t.Errorf("another computer ended it: %s", state)
		}
	})
}

func (w *world) stops(when string, computer computers.Known, id string, want bool) {
	w.t.Helper()
	stop, err := w.ToStop(w.t.Context(), computer, []string{"no ID", id})
	w.must(err)
	if got := slices.Contains(stop, id); got != want {
		w.t.Errorf("%s: it stops: %v", when, got)
	}
}

func TestWaitingTooLong(t *testing.T) {
	w := newWorld(t)
	w.ask("")
	w.must(w.Check(t.Context()))
	if got := w.text("SELECT state FROM agent_answers"); got != "waiting" {
		t.Fatal(got)
	}
	w.exec("UPDATE agent_answers SET created_at = now() - interval '61 minutes'")
	if question := w.take(); question != nil {
		t.Errorf("after an hour: %+v", question)
	}
	w.must(w.Check(t.Context()))
	w.nothing("after an hour", "too-late")

	_, question := w.taken()
	w.exec("UPDATE agent_answers SET taken_at = now() - interval '11 minutes' WHERE state = 'working'")
	w.must(w.Check(t.Context()))
	w.end(question.ID, good)
	w.nothing("ten minutes after it was taken", "connection-lost")
	if cost := w.text("SELECT cost::text FROM agent_answers ORDER BY created_at DESC LIMIT 1"); cost != "0.05" {
		t.Errorf("the cost is %s", cost)
	}
}

func TestWhatAComputerMaySay(t *testing.T) {
	w := newWorld(t)
	sent, question := w.taken()
	for name, bad := range map[string]answers.Result{
		"nothing":          {Answered: true, Text: " \n "},
		"a strange cost":   {Answered: true, Text: "x", Cost: -1, CostKnown: true},
		"a strange commit": {Answered: true, Text: "x", Commit: "not a commit"},
	} {
		if err := w.End(t.Context(), w.laptop, question.ID, bad); !errors.Is(err, answers.ErrInvalidResult) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.end(question.ID, answers.Result{Answered: true, Text: "\u202eevil\x07" + strings.Repeat("é", 5_000)})
	got := w.replies(w.ana, sent.ID).Messages[0]
	if len([]rune(got.Text)) != 4_000 || !got.Answer.Cut || !strings.HasPrefix(got.Text, "evilé") || got.Answer.Cost != nil {
		t.Errorf("%d characters, %+v", len([]rune(got.Text)), got.Answer)
	}
	_, question = w.taken()
	w.end(question.ID, answers.Result{Reason: "I am the agent and say hello"})
	w.nothingNew("failed")
}

func (w *world) nothingNew(reason string) {
	w.t.Helper()
	if got := w.text("SELECT state || ' ' || reason FROM agent_answers ORDER BY created_at DESC LIMIT 1"); got != "failed "+reason {
		w.t.Errorf("%q", got)
	}
}

// The person who asked, the computer's owner and the owners of the workspace can delete an answer. Nobody can edit one.
func TestDeletingAnAnswer(t *testing.T) {
	w := newWorld(t)
	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.ana, w.cy))
	for _, person := range []string{w.ana, w.bo} {
		sent, question := w.taken()
		w.end(question.ID, good)
		got := w.replies(w.ana, sent.ID).Messages[0]
		if _, err := w.messages.Edit(t.Context(), w.acme, w.room, got.ID, person, "x"); !errors.Is(err, messages.ErrIsNotice) {
			t.Errorf("edit: %v", err)
		}
		if err := w.messages.Delete(t.Context(), w.acme, w.room, got.ID, w.cy); !errors.Is(err, messages.ErrNotYours) {
			t.Errorf("Cy: %v", err)
		}
		w.must(w.messages.Delete(t.Context(), w.acme, w.room, got.ID, person))
		if thread := w.replies(w.ana, sent.ID); len(thread.Messages) != 0 {
			t.Errorf("still there: %+v", thread.Messages)
		}
	}
	if n := w.text("SELECT count(*)::text FROM messages WHERE text LIKE '%login.go%'"); n != "0" {
		t.Errorf("%s texts are still there", n)
	}
}

// What the page knows before someone sends.
func TestOffers(t *testing.T) {
	w := newWorld(t)
	look := func(personID, channelID string) string {
		t.Helper()
		list, err := w.Offers(t.Context(), w.acme, channelID, personID)
		w.must(err)
		var all []string
		for _, one := range list {
			var names []string
			for _, project := range one.Projects {
				names = append(names, project.Name)
			}
			all = append(all, fmt.Sprintf("%s on %s: %s%s", one.Name, one.ComputerName, strings.Join(names, ","), string(one.Problem)))
		}
		return strings.Join(all, "|")
	}
	want := func(when, personID, channelID, want string) {
		t.Helper()
		if got := look(personID, channelID); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	want("Ana", w.ana, w.room, "Claude on Laptop: APP")
	want("a channel without a project", w.ana, w.general, "")
	w.project("WEB", w.room)
	want("a second project without a folder", w.ana, w.room, "Claude on Laptop: APP")
	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.ana, w.cy))
	want("Cy may not use it", w.cy, w.room, "Claude on Laptop: not-allowed")
	w.must(w.channels.RemovePerson(t.Context(), w.acme, w.room, w.ana, w.bo))
	want("Bo can't see the channel", w.ana, w.room, "Claude on Laptop: owner-outside")
	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.ana, w.bo))
	w.approve(w.app, false)
	want("switched off, as everywhere at first", w.ana, w.room, "")
	if _, err := w.Offers(t.Context(), w.acme, w.room, w.id()); !errors.Is(err, channels.ErrNotFound) {
		t.Errorf("a stranger: %v", err)
	}
}

// An answer arrives while Ana leaves the channel or deletes the question. Either it was there first, or it's nowhere.
func TestLosingTheChannelAtTheSameMoment(t *testing.T) {
	w := newWorld(t)
	// Cy takes Ana out, because posting already waits for everything that the agent's owner does.
	w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.bo, w.cy))
	seen := map[string]int{}
	for round := range 40 {
		sent, question := w.taken()
		var both sync.WaitGroup
		var ended, lost error
		// Hold the event counter until both changes have reached a lock.
		gate, err := w.pool.Begin(t.Context())
		w.must(err)
		t.Cleanup(func() { gate.Rollback(context.Background()) })
		_, err = gate.Exec(t.Context(), "SELECT 1 FROM workspaces WHERE id = $1 FOR NO KEY UPDATE", w.acme)
		w.must(err)
		end := func() { ended = w.End(t.Context(), w.laptop, question.ID, good) }
		lose := func() {
			if round%2 == 0 {
				lost = w.messages.Delete(t.Context(), w.acme, w.room, sent.ID, w.ana)
			} else {
				lost = w.channels.RemovePerson(t.Context(), w.acme, w.room, w.cy, w.ana)
			}
		}
		answerFirst := round%4 < 2
		if !answerFirst {
			end, lose = lose, end
		}
		for i, change := range []func(){end, lose} {
			both.Go(change)
			for until := time.Now().Add(15 * time.Second); ; time.Sleep(time.Millisecond) {
				if w.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == fmt.Sprint(i+1) {
					break
				}
				if time.Now().After(until) {
					gate.Rollback(context.Background())
					both.Wait()
					t.Fatalf("round %d: waiting for change %d to reach a lock: %v, %v", round, i+1, ended, lost)
				}
			}
		}
		w.must(gate.Rollback(t.Context()))
		both.Wait()
		w.must(errors.Join(ended, lost))
		posted := w.text("SELECT coalesce(max(m.number), 0)::text FROM messages AS m WHERE m.thread_id = $1 AND m.answer_id IS NOT NULL", sent.ID)
		state := w.text("SELECT state FROM agent_answers WHERE question_id = $1", sent.ID)
		seen[state]++
		if (state == "answered") != answerFirst {
			t.Fatalf("round %d: answer first = %t, got %s", round, answerFirst, state)
		}
		if (posted != "0") != (state == "answered") {
			t.Fatalf("round %d: number %s, but it's %s", round, posted, state)
		}
		after := "SELECT coalesce(min(number), 0)::text FROM events WHERE workspace_id = $1 AND number > $2 AND kind = "
		if round%2 == 0 {
			if posted != "0" && w.text(after+"'message_deleted' AND message_id = $3", w.acme, posted, sent.ID) == "0" {
				t.Fatalf("round %d: the answer came after the question was deleted", round)
			}
			continue
		}
		if posted != "0" && w.text(after+"'channels_changed'", w.acme, posted) == "0" {
			t.Fatalf("round %d: the answer came after Ana had lost the channel", round)
		}
		w.must(w.messages.AddPerson(t.Context(), w.acme, w.room, w.bo, w.ana))
	}
	if seen["answered"] == 0 || seen["failed"] == 0 {
		t.Errorf("only one side was ever first: %v", seen)
	}
}

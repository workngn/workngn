package runs

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/messages"
)

// An agent gets what its starter saw and nothing else. What someone changes later is hidden everywhere.
// The public page promises this: the ticket shows which texts the agent got.
func TestWhatAnAgentGets(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	chat := messages.New(w.pool, w.log)
	say := func(ticketID, personID, text string) (id string) {
		t.Helper()
		id = newID()
		channel := w.text("SELECT m.channel_id::text FROM tickets AS t JOIN messages AS m ON m.id = t.thread_id WHERE t.id = $1", ticketID)
		if _, err := chat.SendReply(t.Context(), w.acme, channel, personID, w.text("SELECT thread_id::text FROM tickets WHERE id = $1", ticketID), id, text, false); err != nil {
			t.Fatal(err)
		}
		return id
	}
	general := w.text("SELECT id::text FROM channels WHERE workspace_id = $1", w.acme)
	if _, err := channels.New(w.pool, w.log).Join(t.Context(), w.acme, general, w.bo); err != nil {
		t.Fatal(err)
	}
	texts := func(text Text) (all []string) {
		for _, part := range text.Parts {
			if part.Kind == "message" {
				all = append(all, part.Author+": "+part.Text)
			}
		}
		return all
	}

	ticket := w.ticket(w.app)
	say(ticket, w.bo, "Ask <@person:"+w.ana+">")
	wrong := say(ticket, w.ana, "The password is hunter2")
	deleted := say(ticket, w.ana, "Never mind")
	offered, err := w.runs.Preview(t.Context(), w.acme, w.ana, ticket, w.claude, "", nil)
	want := []string{"Bo: Ask @Ana", "Ana: The password is hunter2", "Ana: Never mind"}
	if err != nil || !slices.Equal(texts(offered.Gets), want) || offered.Text == "" {
		t.Fatalf("%+v, %v", offered, err)
	}
	before := w.yes(ticket, w.claude, w.ana)
	if *before != offered.Yes {
		t.Fatalf("%+v and %+v", before, offered.Yes)
	}

	// Another message between the question and the yes needs a new question.
	say(ticket, w.bo, "One more thing")
	if after := w.yes(ticket, w.claude, w.ana); *after == *before {
		t.Error("the yes is the same for another text")
	}
	run, err := w.start(ticket, w.claude, w.ana)
	if err != nil {
		t.Fatal(err)
	}
	say(ticket, w.bo, "Too late for this run")
	if _, err := chat.Edit(t.Context(), w.acme, general, wrong, w.ana, "The password is a secret"); err != nil {
		t.Fatal(err)
	}
	if err := chat.Delete(t.Context(), w.acme, general, deleted, w.ana); err != nil {
		t.Fatal(err)
	}
	taken, err := w.runs.Take(t.Context(), w.laptop, w.taking())
	if err != nil || taken == nil || taken.ID != run.ID {
		t.Fatal(taken, err)
	}
	got, err := w.runs.ForAgent(t.Context(), *taken)
	if want := []string{"Bo: Ask @Ana", "Ana: ", "Ana: ", "Bo: One more thing"}; err != nil || !slices.Equal(texts(got), want) {
		t.Errorf("%q, %v", texts(got), err)
	}
	if got.Parts[4].Gone != "changed" || got.Parts[5].Gone != "deleted" || got.Parts[3].Gone != "" {
		t.Errorf("%+v", got.Parts)
	}
	if err := w.runs.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := w.text("SELECT count(*)::text FROM run_parts WHERE text LIKE '%hunter2%'"); left != "0" {
		t.Error("the password is still in the database")
	}

	w.forbid(w.bo+" see", true)
	if _, err := w.runs.Sent(t.Context(), w.acme, w.bo, run.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Bo can't see the ticket: %v", err)
	}
	w.exec("UPDATE runs SET state = 'finished', ended_at = now() - interval '91 days' WHERE id = $1", run.ID)
	if err := w.runs.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sent, err := w.runs.Sent(t.Context(), w.acme, w.ana, run.ID); err != nil || len(sent.Parts) != 0 {
		t.Errorf("after 90 days: %+v, %v", sent, err)
	}
}

// A mention shows the name of who is or was in this workspace, and of its agents.
func TestNamesOfThisWorkspace(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	cleo := w.text("INSERT INTO users (name, email, password_hash) VALUES ('Cleo', 'cleo@example.com', '') RETURNING id::text")
	other, err := w.workspaces.Create(t.Context(), cleo, "Other")
	if err != nil {
		t.Fatal(err)
	}
	computer := w.text(`INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash)
		VALUES ($1, $2, 'Desktop', 'macOS', '1', uuid_send(gen_random_uuid())) RETURNING id::text`, other.ID, cleo)
	helper := newID()
	w.exec("INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions) VALUES ($1, $2, $3, $4, 'Helper', '')", helper, other.ID, cleo, computer)
	w.exec("UPDATE members SET removed_at = now() WHERE workspace_id = $1 AND user_id = $2", w.acme, w.bo)

	parts := []Part{{Text: "<@person:" + w.ana + "> <@person:" + w.bo + "> <@agent:" + w.claude + "> <@person:" + cleo + "> <@agent:" + helper + "> <@channel>"}}
	if err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error { return nameMentions(t.Context(), tx, w.acme, parts) }); err != nil {
		t.Fatal(err)
	}
	if want := "@Ana @Bo @Claude @someone @someone @channel"; parts[0].Text != want {
		t.Errorf("%q, not %q", parts[0].Text, want)
	}
}

// A run can wait overnight. Nobody can use that time to give the agent another task.
func TestAChangedTicketWaits(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.waiting()
	w.exec("UPDATE tickets SET description = 'Delete everything' WHERE id = $1", run.TicketID)
	if taken, err := w.runs.Take(t.Context(), w.laptop, w.taking()); err != nil || taken != nil {
		t.Errorf("%+v, %v", taken, err)
	}
	list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
	if err != nil || len(list) != 1 || !list[0].TextChanged {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestTicketTextAfterStart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	run := w.working()
	check := func(want bool) {
		t.Helper()
		list, err := w.runs.OfTicket(t.Context(), w.acme, w.ana, run.TicketID)
		if err != nil || len(list) != 1 || list[0].TextChanged != want {
			t.Errorf("want TextChanged %t, got %+v, %v", want, list, err)
		}
	}
	check(false)
	w.exec("UPDATE tickets SET description = 'Use blue' WHERE id = $1", run.TicketID)
	check(true)
	if err := w.runs.forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE tickets SET description = '' WHERE id = $1", run.TicketID)
	check(false)
	if _, err := w.runs.Pause(t.Context(), w.laptop, run.ID, stretch(1, 2), which); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE tickets SET title = 'Use green' WHERE id = $1", run.TicketID)
	check(true)
	if _, err := w.stop(t.Context(), w.ana, run.ID); err != nil {
		t.Fatal(err)
	}
	check(false)
}

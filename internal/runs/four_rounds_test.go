package runs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestFourRoundsOnTheTicket(t *testing.T) {
	ctx := t.Context()
	w := newWorld(t)
	w.approve(w.laptop)
	run := w.given()
	description := ""
	var want []Comment
	check := func(text Text) {
		t.Helper()
		seen := false
		count := 0
		for _, p := range text.Parts {
			switch p.Kind {
			case "description":
				seen = true
				if p.Text != description || p.Gone != "" {
					t.Fatalf("description: %+v", p)
				}
			case "comment":
				if count >= len(want) || p.CommentID != want[count].ID || p.Text != want[count].Text || p.Author != "Ana" {
					t.Fatalf("unexpected comment: %+v", p)
				}
				place := want[count].Place
				if (p.Place == nil) != (place == nil) || place != nil && *p.Place != *place {
					t.Fatalf("got %+v, want %+v", p.Place, place)
				}
				count++
			}
		}
		if !seen || count != len(want) {
			t.Fatalf("description present: %v, got %d of %d comments", seen, count, len(want))
		}
	}
	for i, count := range []int{6, 2, 1, 0} {
		w.begins(run)
		text, err := w.runs.ForAgent(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		check(text)
		piece := onePiece()
		piece.Commit = fmt.Sprintf("abc%d", i+1)
		result := Result{State: Finished, Branch: piece.Branch, Commit: piece.Commit, Work: &piece.Work, Tokens: &Tokens{Input: int64(i+1) * 10, Cached: 2, Output: 3}}
		w.end(run, result)
		w.exec("UPDATE run_stretches SET taken_at = ended_at - interval '1 minute' WHERE run_id = $1", run.ID)
		if count == 0 {
			break
		}
		file := &piece.Files[0]
		file.Name = "retry.txt"
		file.Added, file.Removed = count, 0
		file.Parts = []Place{{OldStart: 1, NewStart: 1}}
		for j := range count {
			file.Parts[0].Lines = append(file.Parts[0].Lines, fmt.Sprintf("+round %d line %d", i+1, j+1))
		}
		if err := w.runs.AddChanges(ctx, w.laptop, run.ID, piece); err != nil {
			t.Fatal(err)
		}
		want = nil
		for j := range count {
			comment := NewComment{ID: newID(), Text: fmt.Sprintf("Request %d.%d", i+1, j+1)}
			if count > 1 {
				comment.File, comment.Side, comment.Line = 1, "new", j+1
			}
			saved, err := w.runs.AddComment(ctx, w.acme, w.ana, run.ID, comment)
			if err != nil {
				t.Fatal(err)
			}
			if count > 1 && (saved.Place == nil || saved.Place.File != "retry.txt" || saved.Place.Line != j+1 || saved.Place.Quote != file.Parts[0].Lines[j][1:]) {
				t.Fatalf("line: %+v", saved.Place)
			}
			want = append(want, saved)
		}
		if i == 1 {
			stale, err := w.back(w.ana, run)
			if err != nil {
				t.Fatal(err)
			}
			description = "Try twice."
			w.exec("UPDATE tickets SET description = $2 WHERE id = $1", run.TicketID, description)
			if err := w.send(w.ana, run, stale); !errors.Is(err, ErrNeedsYes) {
				t.Fatalf("stale preview: %v", err)
			}
		}
		preview, err := w.runs.Preview(ctx, w.acme, w.ana, run.TicketID, "", run.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		check(preview.Gets)
		if err := w.send(w.ana, run, &preview.Yes); err != nil {
			t.Fatal(err)
		}
		run = w.newestRun(run)
	}
	list, err := w.runs.OfTicket(ctx, w.acme, w.ana, run.TicketID)
	if err != nil || len(list) != 4 {
		t.Fatalf("%d runs: %v", len(list), err)
	}
	for i, r := range list {
		if r.Number != 4-i || r.Continues != 3-i || r.Worked != 60 {
			t.Errorf("run %d follows %d, worked %d seconds", r.Number, r.Continues, r.Worked)
		}
	}
	var total Tokens
	err = w.pool.QueryRow(ctx, `SELECT sum(tokens_in),sum(tokens_cached),sum(tokens_out) FROM run_stretches JOIN runs ON runs.id=run_id WHERE runs.ticket_id=$1`, run.TicketID).Scan(&total.Input, &total.Cached, &total.Output)
	if err != nil || total != (Tokens{Input: 100, Cached: 8, Output: 12}) {
		t.Fatalf("tokens: %+v, %v", total, err)
	}
}

func TestFourRoundsStoppedBeforeWork(t *testing.T) {
	w := newWorld(t)
	w.approve(w.laptop)
	first := w.readable()
	var want []Comment
	for i := range 4 {
		want = append(want, w.comment(w.ana, first, strings.Repeat("界", 9999)+fmt.Sprint(i)))
	}
	if _, err := w.runs.AddComment(t.Context(), w.acme, w.ana, first.ID, NewComment{ID: newID(), Text: "x"}); !errors.Is(err, ErrFullComments) {
		t.Fatalf("over 40,000: %v", err)
	}
	run := first
	for range 2 {
		run = w.sentBack(w.ana, run)
		if err := w.withRuns().StopRun(t.Context(), w.acme, w.ana, run.ID); err != nil {
			t.Fatal(err)
		}
	}
	last := w.sentBack(w.ana, run)
	w.begins(last)
	text, err := w.runs.ForAgent(t.Context(), last)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range text.Parts {
		if part.Kind != "comment" {
			continue
		}
		if len(want) == 0 || part.CommentID != want[0].ID || part.Text != want[0].Text {
			t.Fatal("unexpected or incomplete comment")
		}
		want = want[1:]
	}
	if len(want) != 0 {
		t.Fatalf("%d missing comments", len(want))
	}
}

// The computer had the earlier copy already, so it reports the work in there. But no agent got the comment.
func TestFourRoundsStoppedWhilePreparing(t *testing.T) {
	w := newWorld(t)
	w.approve(w.laptop)
	first := w.readable()
	want := w.comment(w.ana, first, "Shorter")
	run := first
	piece := onePiece()
	for _, result := range []Result{{State: Failed, Reason: "no-secrets"}, {State: Stopped, Reason: "person"}} {
		run = w.sentBack(w.ana, run)
		w.begins(run)
		result.CostKnown, result.Branch, result.Commit, result.Work = true, piece.Branch, piece.Commit, &piece.Work
		w.end(run, result)
		if list, err := w.runs.Comments(t.Context(), w.acme, w.ana, first.ID); err != nil || len(list) != 1 || list[0].SentWith != 0 {
			t.Fatalf("nobody got it: %+v, %v", list, err)
		}
	}
	run = w.sentBack(w.ana, run)
	w.begins(run)
	text, err := w.runs.ForAgent(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, part := range text.Parts {
		if part.Kind == "comment" {
			got = append(got, part.CommentID)
		}
	}
	if len(got) != 1 || got[0] != want.ID {
		t.Fatalf("comments in the next round: %v", got)
	}
	// This agent worked before it failed, so it had the comment.
	w.end(run, Result{State: Failed, Reason: "error", Version: "2.1.0", CostKnown: true, Branch: piece.Branch, Commit: piece.Commit, Work: &piece.Work})
	if list, err := w.runs.Comments(t.Context(), w.acme, w.ana, first.ID); err != nil || len(list) != 1 || list[0].SentWith != run.Number {
		t.Fatalf("the agent had it: %+v, %v", list, err)
	}
	next, err := w.runs.Preview(t.Context(), w.acme, w.ana, run.TicketID, "", run.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range next.Gets.Parts {
		if part.Kind == "comment" {
			t.Errorf("sent twice: %+v", part)
		}
	}
}

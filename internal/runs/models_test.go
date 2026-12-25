package runs

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

// The starter gets the model that they saw. For one run they can take another one, but a full name only if it
// is the agent's: its owner typed it.
func TestTheModelOfARun(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.exec("UPDATE agents SET model = 'claude-opus-5-6', level = 'low' WHERE id = $1", w.claude)
	for _, test := range []struct {
		model, level string
		good         bool
	}{
		{"claude-opus-5-6", "low", true}, {"", "", true}, {"haiku", "max", true},
		{"claude-opus-4-1", "low", false}, {"best", "low", false}, {"haiku", "huge", false},
	} {
		ticket := w.ticket(w.app)
		project := w.text("SELECT project_id::text FROM tickets WHERE id = $1", ticket)
		yes := w.yes(ticket, w.claude, w.ana)
		yes.Model, yes.Level = test.model, test.level
		var run Run
		err := w.change(w.ana, func(tx pgx.Tx) (err error) {
			run, err = w.runs.Start(context.Background(), tx, Order{w.acme, ticket, project, w.claude, w.ana, yes})
			return err
		})
		if !test.good {
			if !errors.Is(err, ErrNeedsYes) {
				t.Errorf("%+v: %v", test, err)
			}
			continue
		}
		if err != nil || run.AskedModel != test.model || run.AskedLevel != test.level {
			t.Errorf("%+v: %+v %v", test, run, err)
		}
	}
}

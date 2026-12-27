package tickets

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Place says where in its column a ticket should go: directly below one ticket, or directly above another.
// If the first isn't in the column any more, the second counts. If both are gone, it goes to the top.
type Place struct {
	Below, Above string // ticket IDs, or empty
}

// findPlace turns a Place into the text that is stored. The caller holds the project's lock, so nobody else
// moves a ticket meanwhile. If the ticket already stands there, it keeps the text it has.
func findPlace(ctx context.Context, tx pgx.Tx, workspaceID, userID string, ticket Ticket, status Status, wanted Place) (string, error) {
	column := column{tx, workspaceID, ticket.ProjectID, status}
	// Only tickets that the person can see count. Otherwise the answer would show where a hidden one is.
	inColumn := func(id string) (string, error) {
		var one pgtype.UUID
		if one.Scan(id) != nil {
			return "", nil
		}
		other, err := look(ctx, tx, workspaceID, userID, one)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", err
		}
		if other.ID == ticket.ID || other.ProjectID != ticket.ProjectID || other.Status != status {
			return "", nil // also if there is no such ticket
		}
		return other.Place, nil
	}

	above, err := inColumn(wanted.Below)
	if err != nil {
		return "", err
	}
	if above != "" {
		id, below, err := column.next(ctx, above)
		if err != nil || id == ticket.ID {
			return ticket.Place, err
		}
		return between(above, below), nil
	}
	below, err := inColumn(wanted.Above)
	if err != nil {
		return "", err
	}
	if below != "" {
		id, above, err := column.previous(ctx, below)
		if err != nil || id == ticket.ID {
			return ticket.Place, err
		}
		return between(above, below), nil
	}
	id, first, err := column.next(ctx, "")
	if err != nil || first != "" && id == ticket.ID { // a new ticket has no ID here, and an empty column has none either
		return ticket.Place, err
	}
	return between("", first), nil
}

// column is all tickets of a project with one status, also those that the person can't see.
type column struct {
	tx                     pgx.Tx
	workspaceID, projectID string
	status                 Status
}

func (c column) next(ctx context.Context, place string) (id, next string, err error) {
	return c.one(ctx, "AND place > $4 ORDER BY place LIMIT 1", place)
}

func (c column) previous(ctx context.Context, place string) (id, previous string, err error) {
	return c.one(ctx, "AND place < $4 ORDER BY place DESC LIMIT 1", place)
}

// one returns nothing if there is no such ticket.
func (c column) one(ctx context.Context, which, place string) (id, found string, err error) {
	err = c.tx.QueryRow(ctx, "SELECT id::text, place FROM tickets WHERE workspace_id = $1 AND project_id = $2 AND status = $3 "+which,
		c.workspaceID, c.projectID, c.status, place).Scan(&id, &found)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	return id, found, err
}

const (
	middle  = "nnnnnnnn" // the first ticket of a column
	letters = 26
)

// between returns a text that comes after "above" and before "below", as in a dictionary. An empty one stands
// for the end of the column.
//
// Counting from the middle gives over 100 billion eight-letter places on each side.
// Inside a gap it takes the middle letter when it can. Repeatedly splitting a gap can
// grow the text without bound. Beyond eight letters it never ends in "a", so another
// place always fits between a prefix and its extension.
func between(above, below string) string {
	switch {
	case above == "" && below == "":
		return middle
	case above == "":
		return count(below, -1)
	case below == "":
		return count(above, +1)
	}
	var place []byte
	limited := true // whether the letters so far are those of "below", so that the next one can't be higher
	for i := 0; ; i++ {
		low, high := 0, letters
		if i < len(above) {
			low = int(above[i] - 'a')
		}
		if limited && i < len(below) {
			high = int(below[i] - 'a')
		}
		if high-low > 1 {
			place = append(place, byte('a'+low+(high-low)/2))
			// A wide gap can differ before the eighth letter. The database needs at least eight.
			for len(place) < len(middle) {
				place = append(place, 'a')
			}
			return string(place)
		}
		place = append(place, byte('a'+low))
		limited = limited && low == high
	}
}

// count goes one step up or down from the first eight letters, as if they were a number.
func count(place string, step int) string {
	// Leave the smallest prefix free so there is always room above the first ticket.
	prefix := place[:len(middle)]
	if step < 0 && prefix <= "aaaaaaab" {
		return between("aaaaaaaa", place)
	}
	digits := []byte(prefix)
	for i := len(digits) - 1; i >= 0; i-- {
		next := int(digits[i]-'a') + step
		digits[i] = byte('a' + (next+letters)%letters)
		if next >= 0 && next < letters {
			return string(digits)
		}
	}
	return place + "n" // past zzzzzzzz
}

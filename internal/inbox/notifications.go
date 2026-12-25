package inbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
)

// Notifications says how a person wants system notifications from a workspace, on any of their
// devices. Their pages decide with it what to show. The inbox doesn't change.
type Notifications struct {
	Off         bool
	PausedUntil *time.Time // chosen by the clock of the person's device, and compared with it there
	HideText    bool       // say only that there is something, and not what or from whom
}

// LoadNotifications returns what a person has chosen. The default is that all of them come, with their text.
func LoadNotifications(ctx context.Context, db *pgxpool.Pool, workspaceID, personID string) (Notifications, error) {
	var now Notifications
	err := db.QueryRow(ctx, `
		SELECT off, paused_until, hide_text FROM notification_choices WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID, personID).Scan(&now.Off, &now.PausedUntil, &now.HideText)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Notifications{}, fmt.Errorf("load notification choices: %w", err)
	}
	return now, nil
}

// SetNotifications replaces what a person has chosen. The person must be locked.
func SetNotifications(ctx context.Context, tx pgx.Tx, workspaceID, personID string, chosen Notifications) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO notification_choices (workspace_id, user_id, off, paused_until, hide_text)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (workspace_id, user_id) DO UPDATE
		SET off = excluded.off, paused_until = excluded.paused_until, hide_text = excluded.hide_text`,
		workspaceID, personID, chosen.Off, chosen.PausedUntil, chosen.HideText)
	if err != nil {
		return fmt.Errorf("save notification choices: %w", err)
	}
	return events.StateChanged(tx, personID)
}

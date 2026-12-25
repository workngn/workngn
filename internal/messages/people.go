package messages

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/members"
)

// AddPerson adds someone from the workspace to a channel, and posts a notice about it. In a private
// channel, the notice says that they can read the earlier messages. If they're already in it, nothing changes.
func (s *Service) AddPerson(ctx context.Context, workspaceID, channelID, userID, personID string) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.LockWith(ctx, tx, workspaceID, userID, personID); err != nil {
			return err
		}
		place, err := LockPlace(ctx, tx, workspaceID, channelID, userID, "")
		if err != nil {
			return err
		}
		line, err := channels.Add(ctx, tx, workspaceID, place.channelID, userID, personID)
		if err != nil || line == "" {
			return err
		}
		_, err = place.PostNotice(ctx, line)
		return err
	})
	if err != nil {
		return fmt.Errorf("add person to a channel: %w", err)
	}
	return nil
}

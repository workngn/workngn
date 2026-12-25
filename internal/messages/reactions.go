package messages

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"workbench/internal/events"
)

const emojiLimit = 20 // different ones for each message

var (
	ErrNotAnEmoji   = errors.New("a reaction must be one standard emoji")
	ErrTooManyEmoji = errors.New("a message can have at most 20 different emoji")
)

// Reaction is one emoji under a message, with everyone who chose it, the first one first.
type Reaction struct {
	Emoji  string   `json:"emoji"`
	People []Person `json:"people"`
}

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// scripts/emoji.mjs makes this list of every standard emoji.
//
//go:embed emoji.txt
var emojiList string

// standardEmoji finds an emoji by its text without colorSign.
var standardEmoji = func() map[string]string {
	all := map[string]string{}
	for _, emoji := range strings.Fields(emojiList) {
		all[strings.ReplaceAll(emoji, colorSign, "")] = emoji
	}
	return all
}()

// colorSign is an invisible character that asks for the colored version of a sign, such as ❤️ instead
// of ❤. Not every keyboard adds it, and the two must count as the same reaction.
const colorSign = "\ufe0f"

// React adds a person's reaction to a message, or takes it back. If it's already like that, nothing
// changes. Who may do it is the same as for sending, so only people in the channel, while it's open.
func (s *Service) React(ctx context.Context, workspaceID, channelID, messageID, userID, emoji string, wanted bool) error {
	emoji, known := standardEmoji[strings.ReplaceAll(emoji, colorSign, "")]
	if !known {
		return ErrNotAnEmoji
	}
	return s.withMessage(ctx, workspaceID, channelID, messageID, userID, func(tx pgx.Tx, person actor, message *Message) error {
		if !person.joined {
			return ErrNotJoined
		}
		if message.Notice && message.Answer == nil {
			return ErrIsNotice
		}
		at := slices.IndexFunc(message.Reactions, func(one Reaction) bool { return one.Emoji == emoji })
		there := at >= 0 && slices.ContainsFunc(message.Reactions[at].People, func(one Person) bool { return one.ID == userID })
		if there == wanted {
			return nil
		}
		if wanted && at < 0 && len(message.Reactions) >= emojiLimit {
			return ErrTooManyEmoji
		}
		number, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.MessageChanged, ChannelID: channelID, MessageID: message.ID})
		if err != nil {
			return err
		}
		if wanted {
			_, err = tx.Exec(ctx, "INSERT INTO reactions (workspace_id, message_id, emoji, user_id, number) VALUES ($1, $2, $3, $4, $5)",
				workspaceID, message.ID, emoji, userID, number)
		} else {
			_, err = tx.Exec(ctx, "DELETE FROM reactions WHERE workspace_id = $1 AND message_id = $2 AND emoji = $3 AND user_id = $4",
				workspaceID, message.ID, emoji, userID)
		}
		if err != nil {
			return fmt.Errorf("save reaction: %w", err)
		}
		return nil
	})
}

-- +goose Up

-- What each person wants to hear about from a channel. It's part of their place in the channel, so
-- leaving forgets it. Conversations don't use it: every message there reaches the inbox.
ALTER TABLE channel_members
    ADD COLUMN notify text NOT NULL DEFAULT 'mentions' CHECK (notify IN ('all', 'mentions', 'muted'));

-- With "all", each message of the channel is an item. It tells each person once too.
DROP INDEX inbox_items_message;
CREATE UNIQUE INDEX inbox_items_message ON inbox_items (workspace_id, message_id, user_id) WHERE kind IN ('mention', 'reply', 'direct', 'message');

-- +goose Down
-- Nobody could read these away any more, so they end with the choice.
DELETE FROM inbox_items WHERE kind = 'message';
DROP INDEX inbox_items_message;
CREATE UNIQUE INDEX inbox_items_message ON inbox_items (workspace_id, message_id, user_id) WHERE kind IN ('mention', 'reply', 'direct');
ALTER TABLE channel_members DROP COLUMN notify;

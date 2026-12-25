-- +goose Up

-- What somebody needs to know: they were mentioned, someone replied to them, and later more. Each
-- line is for one person. Done ones stay for a while, so that this can be undone.
--
-- The channel and the message have no foreign key. Adding an item is the last step of a change, and
-- a key would lock their lines after the workspace's counter. Code ends the items instead.
CREATE TABLE inbox_items (
    id           uuid PRIMARY KEY DEFAULT uuidv7(), -- later items have higher IDs
    workspace_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    kind         text NOT NULL, -- 'mention', 'reply', or a word of another team
    channel_id   uuid,          -- only people who can see this channel may see the item
    message_id   uuid,
    about        text NOT NULL DEFAULT '', -- what another team needs to open it, such as a ticket's ID
    text         text NOT NULL DEFAULT '', -- the line to show. Mentions and replies show their message
    created_at   timestamptz NOT NULL DEFAULT now(),
    done_at      timestamptz, -- empty while it's in the inbox
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX inbox_items_person ON inbox_items (workspace_id, user_id, done_at, id);
-- A message tells each person once, also if it mentions them in a thread that they follow.
CREATE UNIQUE INDEX inbox_items_message ON inbox_items (workspace_id, message_id, user_id) WHERE kind IN ('mention', 'reply');

-- +goose Down
DROP TABLE inbox_items;

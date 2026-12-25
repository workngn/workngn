-- +goose Up

-- The number of the newest message. Taking the next one locks the workspace's line until the
-- message is saved, so number 8 can never appear before number 7.
ALTER TABLE workspaces ADD COLUMN last_number bigint NOT NULL DEFAULT 0;

CREATE TABLE messages (
    workspace_id uuid NOT NULL,
    id           uuid NOT NULL, -- chosen by the page, so sending again can't post twice
    channel_id   uuid NOT NULL,
    author_id    uuid NOT NULL,
    number       bigint NOT NULL, -- the order in the workspace
    text         text NOT NULL,
    sent_at      timestamptz NOT NULL DEFAULT now(),
    edited_at    timestamptz,
    deleted_at   timestamptz, -- the line stays, so that sending again can't bring the message back
    PRIMARY KEY (workspace_id, id),
    UNIQUE (workspace_id, number),
    FOREIGN KEY (workspace_id, channel_id) REFERENCES channels (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, author_id) REFERENCES members (workspace_id, user_id),
    CHECK (deleted_at IS NULL OR text = '') -- deleting really removes the text
);
CREATE INDEX messages_in_channel ON messages (channel_id, number) WHERE deleted_at IS NULL;

-- +goose Down
DROP TABLE messages;
ALTER TABLE workspaces DROP COLUMN last_number;

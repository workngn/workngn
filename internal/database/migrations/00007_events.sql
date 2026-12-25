-- +goose Up

-- What changed in each workspace, in order. Pages that were away ask for what they missed.
-- A line holds only the kind of change and IDs, never text, so deleting a message leaves no copy here.
CREATE TABLE events (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    number       bigint NOT NULL, -- from workspaces.last_number, without gaps
    kind         text NOT NULL,
    channel_id   uuid,
    message_id   uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, number)
);

-- +goose Down
DROP TABLE events;

-- +goose Up
CREATE TABLE channels (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name         text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz, -- empty while the channel is in use
    UNIQUE (workspace_id, name), -- archived channels keep their name, so they can come back
    UNIQUE (workspace_id, id), -- lets other tables point at "this channel in this workspace"
    CHECK (name <> 'general' OR archived_at IS NULL)
);

-- Who joined a channel. The database refuses a person or channel from another workspace.
CREATE TABLE channel_members (
    workspace_id uuid NOT NULL,
    channel_id   uuid NOT NULL,
    user_id      uuid NOT NULL,
    joined_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, user_id),
    FOREIGN KEY (workspace_id, channel_id) REFERENCES channels (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX channel_members_person ON channel_members (workspace_id, user_id);

-- Workspaces that already exist get #general too, with everyone in it.
INSERT INTO channels (workspace_id, name) SELECT id, 'general' FROM workspaces;
INSERT INTO channel_members (workspace_id, channel_id, user_id)
SELECT m.workspace_id, c.id, m.user_id
FROM members AS m JOIN channels AS c ON c.workspace_id = m.workspace_id
WHERE m.removed_at IS NULL;

-- +goose Down
DROP TABLE channel_members;
DROP TABLE channels;

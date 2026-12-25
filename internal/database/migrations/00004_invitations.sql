-- +goose Up

-- A link that lets people join a workspace. Cancelling a link deletes its line.
-- Only a hash of its secret code is stored, so a leaked copy of this table opens nothing.
CREATE TABLE invitations (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    code_hash    bytea NOT NULL UNIQUE,
    created_by   uuid NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX invitations_workspace_id ON invitations (workspace_id);

-- +goose Down
DROP TABLE invitations;

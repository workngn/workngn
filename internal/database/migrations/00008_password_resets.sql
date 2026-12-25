-- +goose Up

-- A link that lets someone choose a new password. Each person has one at most, so a new link
-- replaces the older one, and using a link deletes its line.
-- Only a hash of its secret code is stored, so a leaked copy of this table opens nothing.
CREATE TABLE password_resets (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    code_hash  bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE password_resets;

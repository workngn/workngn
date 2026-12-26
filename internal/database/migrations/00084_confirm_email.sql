-- +goose Up

-- A new email address that waits until its owner opens the link sent there. Each person has one at most, so
-- another address replaces it. Only a hash of the link's secret code is stored.
-- The address isn't unique: whether somebody else has it already shows only when the link is used.
CREATE TABLE email_changes (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    email      citext NOT NULL,
    code_hash  bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE email_changes;

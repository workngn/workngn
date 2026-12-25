-- +goose Up
CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT uuidv7(),
    name          text NOT NULL,
    email         citext NOT NULL UNIQUE,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- One line for each browser that is signed in. Only a hash of its secret code is stored,
-- so a leaked copy of this table can't be used to sign in.
CREATE TABLE sessions (
    code_hash    bytea PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    last_used_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_id ON sessions (user_id);

-- Counts recent sign-in attempts, to slow down guessing.
-- The key is "email:..." or "address:...". A successful sign-in takes its own attempt back.
CREATE TABLE sign_in_attempts (
    key          citext PRIMARY KEY,
    attempts     integer NOT NULL,
    last_attempt timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE sign_in_attempts;
DROP TABLE sessions;
DROP TABLE users;

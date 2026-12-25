-- +goose Up

-- A computer that asks to be connected, for 10 minutes. It has a short code for the page, and a
-- secret key of its own. Both are stored as hashes. The key's hash moves to computers after a yes.
CREATE TABLE pairings (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    code_hash    bytea NOT NULL UNIQUE,
    key_hash     bytea NOT NULL UNIQUE,
    name         text NOT NULL,
    system       text NOT NULL,
    version      text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    -- Who entered the code, and where. Empty until then, and never changed afterwards.
    workspace_id uuid,
    user_id      uuid,
    email        text, -- as it was then, for the question on the computer
    answer       text CHECK (answer IN ('yes', 'no')), -- empty until the computer answers
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE,
    CHECK (num_nulls(workspace_id, user_id, email) IN (0, 3)),
    CHECK (answer IS DISTINCT FROM 'yes' OR user_id IS NOT NULL)
);
CREATE INDEX pairings_person ON pairings (user_id);
CREATE INDEX pairings_end ON pairings (expires_at); -- every new code counts those that still wait

-- Computers that were connected. The line stays after disconnecting, because runs will point to it.
CREATE TABLE computers (
    id              uuid PRIMARY KEY DEFAULT uuidv7(),
    workspace_id    uuid NOT NULL,
    user_id         uuid NOT NULL, -- whose computer it is
    name            text NOT NULL,
    system          text NOT NULL,
    version         text NOT NULL, -- of the runner
    key_hash        bytea NOT NULL UNIQUE,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_seen_at    timestamptz NOT NULL DEFAULT now(),
    disconnected_at timestamptz, -- empty while its key works
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX computers_person ON computers (workspace_id, user_id);

-- +goose Down
DROP TABLE computers;
DROP TABLE pairings;

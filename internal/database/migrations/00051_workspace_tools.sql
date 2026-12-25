-- +goose Up

-- Whether an agent may look things up in the workspace while it works. Its owner decides it.
ALTER TABLE agents ADD COLUMN workspace_tools boolean NOT NULL DEFAULT false;
-- Whether the person who started a run said yes to that.
ALTER TABLE runs ADD COLUMN workspace_tools boolean NOT NULL DEFAULT false;

-- What an agent asked for. There is never a copy of what it got to read.
CREATE TABLE run_requests (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL CHECK (number > 0), -- counted by the computer, so asking again counts once
    kind         text NOT NULL CHECK (kind IN ('search-messages', 'search-tickets', 'read-thread', 'read-ticket')),
    about        text NOT NULL, -- the words, the ID of a message, or the name of a ticket
    asked_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    done         boolean NOT NULL DEFAULT false, -- false if it got nothing, because it wasn't available
    found        integer NOT NULL DEFAULT 0,
    message_id   uuid, -- the first message of the thread that it read
    ticket_id    uuid, -- the ticket that it read
    PRIMARY KEY (run_id, number)
);

-- +goose Down
DROP TABLE run_requests;
ALTER TABLE runs DROP COLUMN workspace_tools;
ALTER TABLE agents DROP COLUMN workspace_tools;

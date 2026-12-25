-- +goose Up

-- What an agent would change in another ticket. Nothing changes until a person accepts it.
-- An empty column is a field that the agent leaves alone.
CREATE TABLE ticket_suggestions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    ticket_id    uuid NOT NULL,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE, -- it also says which agent, and who started it
    made_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- The old values are the ones from when the agent suggested it. If one is different later, nobody can accept.
    title        text,
    old_title    text,
    description  text,
    old_description_version integer,
    status       text CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review', 'done', 'cancelled')),
    old_status   text,
    priority     text CHECK (priority IN ('none', 'low', 'medium', 'high', 'urgent')),
    old_priority text,
    add_label    uuid, -- no foreign keys for these two: if the label is deleted, the suggestion must not
    remove_label uuid, -- lose a part that people have seen. Then nobody can accept it
    state        text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'accepted', 'declined')),
    decided_by   uuid REFERENCES users (id),
    decided_at   timestamptz,
    CHECK (num_nonnulls(title, description, status, priority, add_label, remove_label) > 0),
    CHECK ((title IS NULL) = (old_title IS NULL) AND (description IS NULL) = (old_description_version IS NULL)
        AND (status IS NULL) = (old_status IS NULL) AND (priority IS NULL) = (old_priority IS NULL)),
    CHECK ((state = 'open') = (decided_by IS NULL) AND (decided_by IS NULL) = (decided_at IS NULL)),
    FOREIGN KEY (workspace_id, ticket_id) REFERENCES tickets (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ticket_suggestions_ticket ON ticket_suggestions (workspace_id, ticket_id);
CREATE INDEX ticket_suggestions_run ON ticket_suggestions (run_id);

-- The person who accepts makes the change. This column names the agent that suggested it.
ALTER TABLE ticket_changes
    ADD COLUMN suggested_by uuid REFERENCES agents (id),
    ADD CHECK (suggested_by IS NULL OR person_id IS NOT NULL);
CREATE INDEX ticket_changes_suggested_by ON ticket_changes (suggested_by) WHERE suggested_by IS NOT NULL; -- for deleting a workspace

ALTER TABLE run_requests
    DROP CONSTRAINT run_requests_kind_check,
    ADD CONSTRAINT run_requests_kind_check CHECK (kind IN ('search-messages', 'search-tickets', 'read-thread', 'read-ticket', 'comment', 'create-ticket', 'suggest-change'));

-- +goose Down
DELETE FROM run_requests WHERE kind = 'suggest-change';
ALTER TABLE run_requests
    DROP CONSTRAINT run_requests_kind_check,
    ADD CONSTRAINT run_requests_kind_check CHECK (kind IN ('search-messages', 'search-tickets', 'read-thread', 'read-ticket', 'comment', 'create-ticket'));
ALTER TABLE ticket_changes DROP COLUMN suggested_by;
DROP TABLE ticket_suggestions;

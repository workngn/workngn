-- +goose Up

-- An agent can comment on its ticket and create tickets. author_id and creator_id then say who started
-- its run. These columns say that it was the agent, also when the run is gone.
ALTER TABLE messages
    ADD COLUMN agent_id uuid REFERENCES agents (id),
    ADD CHECK (NOT notice OR agent_id IS NULL),
    DROP CONSTRAINT messages_check4,
    ADD CONSTRAINT messages_run_check CHECK (notice OR agent_id IS NOT NULL OR run_id IS NULL);
ALTER TABLE tickets
    ADD COLUMN made_by uuid REFERENCES agents (id),
    ADD COLUMN made_in uuid REFERENCES runs (id) ON DELETE SET NULL,
    ADD CHECK (made_by IS NOT NULL OR made_in IS NULL);
CREATE INDEX messages_agent ON messages (agent_id) WHERE agent_id IS NOT NULL; -- for deleting a workspace
CREATE INDEX tickets_made_by ON tickets (made_by) WHERE made_by IS NOT NULL;
CREATE INDEX tickets_made_in ON tickets (made_in) WHERE made_in IS NOT NULL;

ALTER TABLE run_requests
    DROP CONSTRAINT run_requests_kind_check,
    ADD CONSTRAINT run_requests_kind_check CHECK (kind IN ('search-messages', 'search-tickets', 'read-thread', 'read-ticket', 'comment', 'create-ticket'));

-- +goose Down
DELETE FROM run_requests WHERE kind IN ('comment', 'create-ticket');
ALTER TABLE run_requests
    DROP CONSTRAINT run_requests_kind_check,
    ADD CONSTRAINT run_requests_kind_check CHECK (kind IN ('search-messages', 'search-tickets', 'read-thread', 'read-ticket'));
ALTER TABLE tickets DROP COLUMN made_in, DROP COLUMN made_by;
UPDATE messages SET run_id = NULL WHERE agent_id IS NOT NULL; -- they become ordinary messages of who started the run
ALTER TABLE messages
    DROP CONSTRAINT messages_run_check,
    DROP COLUMN agent_id,
    ADD CONSTRAINT messages_check4 CHECK (notice OR run_id IS NULL);

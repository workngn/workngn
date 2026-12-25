-- +goose Up

-- A line about an agent's run, such as "Claude finished APP-12". It's a notice, so nobody can change it.
-- Its author is the person who started the run, because every message has one. The page shows the agent.
ALTER TABLE messages
    ADD COLUMN run_id uuid REFERENCES runs (id) ON DELETE SET NULL,
    ADD CHECK (notice OR run_id IS NULL);
CREATE INDEX messages_run ON messages (run_id) WHERE run_id IS NOT NULL; -- for deleting a run

-- +goose Down
ALTER TABLE messages DROP COLUMN run_id; -- and the index with it

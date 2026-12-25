-- +goose Up

-- A run can wait for a person ("paused") and go on later. Each start of the coding tool is a stretch of its
-- own. While a run is paused, nothing of it works, so its agent can take another ticket.
ALTER TABLE runs
    DROP CONSTRAINT runs_state_check,
    ADD CONSTRAINT runs_state_check CHECK (state IN ('waiting', 'working', 'paused', 'finished', 'failed', 'stopped', 'interrupted')),
    ADD COLUMN stretch integer NOT NULL DEFAULT 1, -- the newest one
    ADD COLUMN hold_reason text NOT NULL DEFAULT '', -- why its computer couldn't go on after the answer
    ADD COLUMN held_until timestamptz; -- when it may try again

DROP INDEX runs_one_open;
CREATE UNIQUE INDEX runs_one_open ON runs (workspace_id, ticket_id) WHERE state IN ('waiting', 'working', 'paused');

-- The rule for ended_at has no name of its own, so it's found by its text.
-- +goose StatementBegin
DO $$
DECLARE found text;
BEGIN
    SELECT conname INTO STRICT found FROM pg_constraint
    WHERE conrelid = 'runs'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%ended_at IS NULL%';
    EXECUTE format('ALTER TABLE runs DROP CONSTRAINT %I', found);
END $$;
-- +goose StatementEnd
ALTER TABLE runs ADD CONSTRAINT runs_open_has_no_end CHECK ((state IN ('waiting', 'working', 'paused')) = (ended_at IS NULL));

CREATE TABLE run_stretches (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL CHECK (number > 0),
    claim        uuid NOT NULL UNIQUE, -- also of old stretches, so a question that arrives late can't start anything
    taken_at     timestamptz NOT NULL,
    ended_at     timestamptz,
    reported     boolean NOT NULL DEFAULT false, -- the computer has told us how it ended. Only the first time counts
    cost         double precision NOT NULL DEFAULT 0, -- in US$, only of this stretch
    cost_known   boolean NOT NULL DEFAULT false,
    PRIMARY KEY (run_id, number)
);
INSERT INTO run_stretches (workspace_id, run_id, number, claim, taken_at, ended_at, reported, cost, cost_known)
SELECT workspace_id, id, 1, claim, taken_at, ended_at, reported_at IS NOT NULL, cost, cost_known FROM runs WHERE claim IS NOT NULL;

-- What an agent asked. It's plain text from the agent. The answer is a part of the text that it gets.
CREATE TABLE run_questions (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL CHECK (number > 0),
    text         text NOT NULL,
    choices      text[] NOT NULL DEFAULT '{}',
    asked_at     timestamptz NOT NULL,
    PRIMARY KEY (run_id, number)
);

ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_kind_check,
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer')),
    ADD COLUMN question integer, -- which one an answer belongs to
    ADD COLUMN chosen_by text NOT NULL DEFAULT ''; -- the name of who used someone else's reply as the answer
-- +goose StatementBegin
DO $$
DECLARE found text;
BEGIN
    SELECT conname INTO STRICT found FROM pg_constraint
    WHERE conrelid = 'run_parts'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%message_id IS NOT NULL%';
    EXECUTE format('ALTER TABLE run_parts DROP CONSTRAINT %I', found);
END $$;
-- +goose StatementEnd
ALTER TABLE run_parts ADD CONSTRAINT run_parts_whose CHECK (
    (kind = 'answer') = (question IS NOT NULL) AND (kind IN ('message', 'answer')) = (sent_at IS NOT NULL)
    AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);
-- Whatever the code does, the first answer wins.
CREATE UNIQUE INDEX run_parts_one_answer ON run_parts (run_id, question) WHERE kind = 'answer';

-- +goose Down
DELETE FROM run_parts WHERE kind = 'answer';
ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_whose, DROP CONSTRAINT run_parts_kind_check, DROP COLUMN question, DROP COLUMN chosen_by,
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message')),
    ADD CHECK ((kind = 'message') = (message_id IS NOT NULL) AND (kind = 'message') = (sent_at IS NOT NULL));
DROP TABLE run_questions;
DROP TABLE run_stretches;
UPDATE runs SET state = 'interrupted', ended_at = now() WHERE state = 'paused';
UPDATE runs SET told = state WHERE told = 'paused';
DROP INDEX runs_one_open;
CREATE UNIQUE INDEX runs_one_open ON runs (workspace_id, ticket_id) WHERE state IN ('waiting', 'working');
ALTER TABLE runs
    DROP CONSTRAINT runs_open_has_no_end, DROP CONSTRAINT runs_state_check, DROP COLUMN stretch, DROP COLUMN hold_reason, DROP COLUMN held_until,
    ADD CONSTRAINT runs_state_check CHECK (state IN ('waiting', 'working', 'finished', 'failed', 'stopped', 'interrupted')),
    ADD CHECK ((state IN ('waiting', 'working')) = (ended_at IS NULL));

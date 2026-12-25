-- +goose Up

-- Whether the computer's owner lets agents answer questions about this project in its channel. Only the
-- computer says so, and a runner that doesn't know about answers never does.
ALTER TABLE approved_folders ADD COLUMN answers boolean NOT NULL DEFAULT false;

-- A question to an agent in a channel, and what became of it. It isn't a run: it has no ticket, no log and
-- no copy that stays. The words of the answer are only in its message.
CREATE TABLE agent_answers (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    question_id  uuid NOT NULL, -- the message that asks
    channel_id   uuid NOT NULL,
    agent_id     uuid NOT NULL,
    asker_id     uuid NOT NULL,
    project_id   uuid NOT NULL, -- whose files the agent reads
    computer_id  uuid NOT NULL REFERENCES computers (id) ON DELETE CASCADE, -- the one that the asker saw before sending
    state        text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'working', 'answered', 'failed')),
    reason       text NOT NULL DEFAULT '', -- why it failed, as a short code
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    taken_at     timestamptz,
    ended_at     timestamptz,
    reported_at  timestamptz, -- when the computer told us the result. Later than ended_at if that was too late
    branch       text NOT NULL DEFAULT '', -- what the agent has read
    commit_id    text NOT NULL DEFAULT '',
    cut          boolean NOT NULL DEFAULT false, -- the end of the answer is missing
    cost         double precision, -- in US$. Empty if nobody knows it

    UNIQUE (workspace_id, question_id),
    CHECK (CASE state WHEN 'waiting' THEN taken_at IS NULL WHEN 'failed' THEN true ELSE taken_at IS NOT NULL END),
    CHECK ((state IN ('waiting', 'working')) = (ended_at IS NULL)),
    -- The question is saved a moment later, in the same step.
    FOREIGN KEY (workspace_id, question_id) REFERENCES messages (workspace_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, asker_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX agent_answers_open ON agent_answers (computer_id, created_at) WHERE state IN ('waiting', 'working');
CREATE UNIQUE INDEX agent_answers_one_at_a_time ON agent_answers (computer_id) WHERE state = 'working';

-- An answer is a notice, so nobody can edit it. But unlike other notices, it can be deleted. Its author is
-- the person who asked, because every message has one. The page shows the agent.
ALTER TABLE messages
    ADD COLUMN answer_id uuid REFERENCES agent_answers (id) ON DELETE CASCADE,
    ADD CHECK (notice OR answer_id IS NULL),
    DROP CONSTRAINT messages_check2,
    ADD CONSTRAINT messages_notices_stay CHECK (NOT notice OR (edited_at IS NULL AND (deleted_at IS NULL OR answer_id IS NOT NULL)));
CREATE UNIQUE INDEX messages_answer ON messages (answer_id) WHERE answer_id IS NOT NULL;

-- +goose Down
DELETE FROM messages WHERE answer_id IS NOT NULL; -- without the agent's sign, they would look like the words of a person
ALTER TABLE messages
    DROP COLUMN answer_id, -- and the checks and the index with it
    ADD CONSTRAINT messages_check2 CHECK (NOT notice OR (edited_at IS NULL AND deleted_at IS NULL));
DROP TABLE agent_answers;
ALTER TABLE approved_folders DROP COLUMN answers;

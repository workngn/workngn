-- +goose Up

-- The programs that a computer's owner lets their agents use as tools. The computer decides, and this is only a
-- copy: its paths, arguments and levels stay there.
CREATE TABLE computer_programs (
    computer_id  uuid NOT NULL REFERENCES computers (id) ON DELETE CASCADE,
    id           uuid NOT NULL, -- chosen by the computer, and new after it was removed
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name         text NOT NULL,
    PRIMARY KEY (computer_id, id)
);

-- The ones that the owner of an agent turned on for it. If the agent moves to another computer, they don't count.
CREATE TABLE agent_programs (
    agent_id     uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    computer_id  uuid NOT NULL,
    program_id   uuid NOT NULL,
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    PRIMARY KEY (agent_id, computer_id, program_id),
    FOREIGN KEY (computer_id, program_id) REFERENCES computer_programs (computer_id, id) ON DELETE CASCADE
);
CREATE INDEX agent_programs_program ON agent_programs (computer_id, program_id);

-- A run's tool can be such a program. Then its computer makes the calls, and we only write them down.
ALTER TABLE run_tools ADD COLUMN program boolean NOT NULL DEFAULT false;
ALTER TABLE run_calls ADD COLUMN program boolean NOT NULL DEFAULT false;

-- +goose Down
UPDATE runs SET state = 'interrupted', ended_at = now() WHERE state = 'paused'
    AND EXISTS (SELECT 1 FROM run_questions AS q JOIN run_calls AS c ON c.run_id = q.run_id AND c.number = q.call WHERE q.run_id = runs.id AND c.program);
ALTER TABLE run_calls DROP COLUMN program;
ALTER TABLE run_tools DROP COLUMN program;
DROP TABLE agent_programs;
DROP TABLE computer_programs;

-- +goose Up

-- An agent can also ask for one command that its computer doesn't permit. Then "text" is that command, and
-- only the owner of the computer decides. If nobody has decided in time, that is a no.
ALTER TABLE run_questions
    ADD COLUMN kind text NOT NULL DEFAULT 'question' CHECK (kind IN ('question', 'command')),
    ADD COLUMN reason text NOT NULL DEFAULT '', -- why the agent needs the command, in its own words
    ADD COLUMN until timestamptz, -- when an open request counts as refused
    ADD COLUMN decision text CHECK (decision IN ('refused', 'once', 'run')),
    ADD COLUMN decided_at timestamptz,
    ADD COLUMN decided_by text NOT NULL DEFAULT '', -- their name at that time
    ADD CONSTRAINT run_questions_command CHECK ((kind = 'command') = (until IS NOT NULL)),
    ADD CONSTRAINT run_questions_decided CHECK (
        (decision IS NULL) = (decided_at IS NULL) AND (decision IS NULL) = (decided_by = '')
        AND (decision IS NULL OR kind = 'command' AND decided_at < until));

-- A paused run that needs nobody: its computer goes on by itself, for example after a permitted command.
ALTER TABLE runs ADD COLUMN goes_on boolean NOT NULL DEFAULT false;

-- +goose Down
UPDATE runs SET state = 'interrupted', ended_at = now() WHERE state = 'paused'
    AND (goes_on OR EXISTS (SELECT 1 FROM run_questions AS q WHERE q.run_id = runs.id AND q.kind = 'command'));
DELETE FROM run_questions WHERE kind = 'command';
ALTER TABLE runs DROP COLUMN goes_on;
ALTER TABLE run_questions
    DROP CONSTRAINT run_questions_command, DROP CONSTRAINT run_questions_decided, DROP COLUMN kind, DROP COLUMN reason,
    DROP COLUMN until, DROP COLUMN decision, DROP COLUMN decided_at, DROP COLUMN decided_by;

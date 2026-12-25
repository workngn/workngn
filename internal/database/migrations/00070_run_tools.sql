-- +goose Up

-- The coding tool that the starter said yes to. An agent can get another one later, and that sends the ticket to
-- another company, so it never changes a run that already waits.
ALTER TABLE runs ADD COLUMN tool text NOT NULL DEFAULT 'claude' CHECK (tool IN ('claude', 'codex', 'opencode'));

-- +goose Down
ALTER TABLE runs DROP COLUMN tool;

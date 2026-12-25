-- +goose Up

-- The names of the secrets that a run's agent may use: exactly those that the starter's yes was about.
-- No value is here. The line of a secret can go away at any time, so nothing here points at it.
CREATE TABLE run_secrets (
    workspace_id uuid NOT NULL,
    run_id       uuid NOT NULL,
    name         text NOT NULL,
    website      text NOT NULL,
    fetched_at   timestamptz, -- when the run's computer first got it
    taken_away   boolean NOT NULL DEFAULT false, -- the agent didn't have it any more when the computer last asked
    PRIMARY KEY (run_id, name),
    FOREIGN KEY (run_id) REFERENCES runs (id) ON DELETE CASCADE
);

-- "lost": the computer can't send the changes any more, because it forgot the secrets that it has to hide.
ALTER TABLE runs
    DROP CONSTRAINT runs_changes_check,
    ADD CONSTRAINT runs_changes_check CHECK (changes IN ('', 'here', 'off', 'deleted', 'lost'));

-- +goose Down
UPDATE runs SET changes = '' WHERE changes = 'lost';
ALTER TABLE runs
    DROP CONSTRAINT runs_changes_check,
    ADD CONSTRAINT runs_changes_check CHECK (changes IN ('', 'here', 'off', 'deleted'));
DROP TABLE run_secrets;

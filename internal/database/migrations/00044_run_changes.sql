-- +goose Up

-- What a run changed, file by file, as its computer sends it. It goes away 90 days after the run, or at
-- once if a person deletes it.
CREATE TABLE run_changes (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL CHECK (number > 0),
    name         text NOT NULL,
    old_name     text NOT NULL DEFAULT '', -- only if it was renamed
    kind         text NOT NULL CHECK (kind IN ('added', 'changed', 'deleted', 'renamed')),
    added        integer NOT NULL, -- lines
    removed      integer NOT NULL,
    hidden       integer NOT NULL, -- lines with a hidden place
    executable   boolean NOT NULL,
    missing      text NOT NULL DEFAULT '' CHECK (missing IN ('', 'off', 'binary', 'large', 'secret', 'full')),
    parts        jsonb NOT NULL, -- the changed lines, see Place in internal/runs
    PRIMARY KEY (run_id, number)
);

ALTER TABLE runs
    -- Empty until the computer has sent all of them. Once they are deleted, they never come back.
    ADD COLUMN changes text NOT NULL DEFAULT '' CHECK (changes IN ('', 'here', 'off', 'deleted')),
    ADD COLUMN more_changes integer NOT NULL DEFAULT 0; -- files that are over the limit

-- +goose Down
ALTER TABLE runs DROP COLUMN more_changes, DROP COLUMN changes;
DROP TABLE run_changes;

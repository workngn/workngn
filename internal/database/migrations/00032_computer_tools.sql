-- +goose Up

-- What a computer found when it last looked for the programs that agents need. It is only for showing:
-- before each run, the computer looks by itself. There is no room here for a path, a name or a key.
CREATE TABLE computer_tools (
    computer_id    uuid PRIMARY KEY REFERENCES computers (id) ON DELETE CASCADE,
    git            text NOT NULL CHECK (git IN ('ready', 'missing', 'unknown')),
    claude         text NOT NULL CHECK (claude IN ('ready', 'missing', 'tooOld', 'needsPackages', 'unsupported', 'unknown')),
    claude_version text NOT NULL, -- empty if we don't know it
    checked_at     timestamptz NOT NULL -- by the server's clock
);

-- +goose Down
DROP TABLE computer_tools;

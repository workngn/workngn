-- +goose Up

-- Git can be there and still be too old for agents. Then we also keep its version, to show it.
ALTER TABLE computer_tools
    DROP CONSTRAINT computer_tools_git_check,
    ADD CONSTRAINT computer_tools_git_check CHECK (git IN ('ready', 'missing', 'tooOld', 'unknown')),
    ADD COLUMN git_version text NOT NULL DEFAULT ''; -- empty unless Git is too old

-- +goose Down
UPDATE computer_tools SET git = 'unknown' WHERE git = 'tooOld';
ALTER TABLE computer_tools
    DROP COLUMN git_version,
    DROP CONSTRAINT computer_tools_git_check,
    ADD CONSTRAINT computer_tools_git_check CHECK (git IN ('ready', 'missing', 'unknown'));

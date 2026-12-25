-- +goose Up

-- Whether the computer's owner saved an API key for Claude Code there. The key itself never gets here.
ALTER TABLE computer_tools ADD COLUMN key text NOT NULL DEFAULT 'unsupported' CHECK (key IN ('there', 'missing', 'unknown', 'unsupported'));

-- +goose Down
ALTER TABLE computer_tools DROP COLUMN key;

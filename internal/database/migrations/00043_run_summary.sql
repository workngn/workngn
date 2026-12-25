-- +goose Up

-- The agent's last message and its last commands, see Summary in internal/runs. The log goes away after 90
-- days, and this stays. Empty for a run that never worked, and for those from before.
ALTER TABLE runs ADD COLUMN summary jsonb;

-- +goose Down
ALTER TABLE runs DROP COLUMN summary;

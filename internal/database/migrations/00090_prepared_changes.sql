-- +goose Up

-- Only newer runners report which files the preparation command changed.
ALTER TABLE run_changes ADD COLUMN prepared boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE run_changes DROP COLUMN prepared;

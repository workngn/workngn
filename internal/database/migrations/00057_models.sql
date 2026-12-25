-- +goose Up

-- Empty means the coding tool's own choice.
ALTER TABLE agents
    ADD COLUMN model text NOT NULL DEFAULT '' CHECK (length(model) <= 100),
    ADD COLUMN level text NOT NULL DEFAULT '' CHECK (length(level) <= 20);

-- What the starter said yes to. runs.model is the one that the coding tool then used.
ALTER TABLE runs
    ADD COLUMN asked_model text NOT NULL DEFAULT '' CHECK (length(asked_model) <= 100),
    ADD COLUMN asked_level text NOT NULL DEFAULT '' CHECK (length(asked_level) <= 20);

-- +goose Down
ALTER TABLE runs DROP COLUMN asked_model, DROP COLUMN asked_level;
ALTER TABLE agents DROP COLUMN model, DROP COLUMN level;

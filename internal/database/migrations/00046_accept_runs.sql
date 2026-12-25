-- +goose Up

-- Someone read the result of a run and said that it's good. It merges nothing.
ALTER TABLE runs
    ADD COLUMN accepted_by     uuid REFERENCES users (id),
    ADD COLUMN accepted_at     timestamptz,
    ADD COLUMN accepted_commit text NOT NULL DEFAULT '', -- what the person read. Empty if no file changed
    ADD CHECK ((accepted_by IS NULL) = (accepted_at IS NULL));

-- +goose Down
ALTER TABLE runs DROP COLUMN accepted_commit, DROP COLUMN accepted_at, DROP COLUMN accepted_by;

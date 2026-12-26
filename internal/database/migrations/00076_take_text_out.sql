-- +goose Up

-- An agent's owner can take its instructions out of earlier runs. The text is gone then, and this says who did it
-- and when. The version before this one says that the text was changed.
ALTER TABLE run_parts
    ADD COLUMN taken_out_by text NOT NULL DEFAULT '', -- their name at that time
    ADD COLUMN taken_out_at timestamptz,
    ADD CONSTRAINT run_parts_taken_out CHECK (
        (taken_out_at IS NULL) = (taken_out_by = '') AND (taken_out_at IS NULL OR gone AND kind = 'instructions')
    );

-- +goose Down
ALTER TABLE run_parts DROP COLUMN taken_out_by, DROP COLUMN taken_out_at; -- and the rule with them. The text stays gone

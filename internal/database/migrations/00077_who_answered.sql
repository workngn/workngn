-- +goose Up

-- Who answered an agent's question, or chose somebody else's reply as the answer. The names beside it stay as they
-- were at that moment, because the page shows them. Answers from before have nobody here, and so do those that the
-- version before this one still saves.
ALTER TABLE run_parts
    ADD COLUMN answered_by uuid REFERENCES users (id),
    ADD CONSTRAINT run_parts_answered_by CHECK (answered_by IS NULL OR kind = 'answer');

-- +goose Down
ALTER TABLE run_parts DROP COLUMN answered_by; -- and the rule with it

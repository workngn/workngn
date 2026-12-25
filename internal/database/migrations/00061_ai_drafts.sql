-- +goose Up

-- Drafts of tickets are a second kind of AI help, with their own switch, service and model.
ALTER TABLE ai_uses DROP CONSTRAINT ai_uses_kind_check;
ALTER TABLE ai_uses ADD CONSTRAINT ai_uses_kind_check CHECK (kind IN ('summaries', 'drafts'));

-- +goose Down
DELETE FROM ai_uses WHERE kind = 'drafts';
ALTER TABLE ai_uses DROP CONSTRAINT ai_uses_kind_check;
ALTER TABLE ai_uses ADD CONSTRAINT ai_uses_kind_check CHECK (kind IN ('summaries'));

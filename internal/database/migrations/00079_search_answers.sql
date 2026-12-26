-- +goose Up

-- The search also finds what an agent answered in a channel. That is a notice, unlike the words of a person.
CREATE INDEX messages_found_words ON messages USING gin (words) WHERE deleted_at IS NULL AND (NOT notice OR answer_id IS NOT NULL);
DROP INDEX messages_words;

-- +goose Down
CREATE INDEX messages_words ON messages USING gin (words) WHERE deleted_at IS NULL AND NOT notice;
DROP INDEX messages_found_words;

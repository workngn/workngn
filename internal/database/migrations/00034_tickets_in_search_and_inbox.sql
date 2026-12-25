-- +goose Up

-- What a search looks through, as for messages. Postgres fills it, so it belongs to the text as it is now.
ALTER TABLE tickets ADD COLUMN words tsvector GENERATED ALWAYS AS (search_words(title || ' ' || description)) STORED;
CREATE INDEX tickets_words ON tickets USING gin (words);

-- A ticket can have its thread in another channel than its project. Its item is only there for people
-- who can see both. Empty if there is only one.
ALTER TABLE inbox_items ADD COLUMN other_channel_id uuid;

-- +goose Down
ALTER TABLE inbox_items DROP COLUMN other_channel_id;
ALTER TABLE tickets DROP COLUMN words; -- and the index with it

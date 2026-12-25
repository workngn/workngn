-- +goose Up

-- The words of a text, for searching. Everything but letters and numbers separates them, so a part of
-- an address or of a_name is found too. Mentions are left out: they hold an ID, and the page shows a name.
-- What somebody searches for goes through this as well, so both are always split in the same way.
-- +goose StatementBegin
CREATE FUNCTION search_words(text text) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT to_tsvector('pg_catalog.simple', translate(
        regexp_replace(text, '<@(person:[0-9a-f-]{36}|channel)>', ' ', 'g'),
        '!"#$%&''()*+,-./:;<=>?@[\]^_`{|}~', repeat(' ', 32)
    )) $$;
-- +goose StatementEnd

-- Postgres fills this itself, so it always belongs to the text as it is now. Deleting a message
-- empties its text, and so this too. It's stored because reading the words of many long texts
-- during a search takes seconds.
ALTER TABLE messages ADD COLUMN words tsvector GENERATED ALWAYS AS (search_words(text)) STORED;
CREATE INDEX messages_words ON messages USING gin (words) WHERE deleted_at IS NULL AND NOT notice;

-- +goose Down
ALTER TABLE messages DROP COLUMN words; -- and the index with it
DROP FUNCTION search_words;

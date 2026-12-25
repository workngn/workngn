-- +goose Up

-- "ubersicht" finds "Übersicht", and the other way round. A letter with an accent is taken apart, loses the
-- accent, and is put together again, because other scripts have signs that must stay. That also makes a
-- name from a Mac, which can write "ü" as two signs, the same as any other. The rest is as it was in 00029.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION search_words(text text) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT to_tsvector('pg_catalog.simple', translate(
        normalize(regexp_replace(normalize(
            regexp_replace(text, '<@(person:[0-9a-f-]{36}|channel)>', ' ', 'g'),
        NFD), '[\u0300-\u036f]', '', 'g'), NFC),
        '!"#$%&''()*+,-./:;<=>?@[\]^_`{|}~', repeat(' ', 32)
    )) $$;
-- +goose StatementEnd

-- The words that are stored already have their accents. This writes them anew, and their indexes too.
ALTER TABLE messages ALTER COLUMN words SET EXPRESSION AS (search_words(text));
ALTER TABLE tickets ALTER COLUMN words SET EXPRESSION AS (search_words(title || ' ' || description));

-- Reading the words of every file's name during a search would take longer with each file.
CREATE INDEX files_words ON files USING gin (search_words(name)) WHERE message_id IS NOT NULL AND removed_at IS NULL;

-- +goose Down
DROP INDEX files_words;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION search_words(text text) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT to_tsvector('pg_catalog.simple', translate(
        regexp_replace(text, '<@(person:[0-9a-f-]{36}|channel)>', ' ', 'g'),
        '!"#$%&''()*+,-./:;<=>?@[\]^_`{|}~', repeat(' ', 32)
    )) $$;
-- +goose StatementEnd
ALTER TABLE messages ALTER COLUMN words SET EXPRESSION AS (search_words(text));
ALTER TABLE tickets ALTER COLUMN words SET EXPRESSION AS (search_words(title || ' ' || description));

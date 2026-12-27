-- +goose Up

-- Some Postgres locales discard wide digits, so a search for 'room １２' could match every room.
-- Write digits the same way in the index and the query, before Postgres splits them into words.
LOCK TABLE messages, tickets, files IN SHARE ROW EXCLUSIVE MODE;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION search_words(text text) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT to_tsvector('pg_catalog.simple', translate(
        normalize(regexp_replace(normalize(
            regexp_replace(text, '<@(person:[0-9a-f-]{36}|channel)>', ' ', 'g'),
        NFD), '[\u0300-\u036f]', '', 'g'), NFC),
        '０１２３４５６７８９!"#$%&''()*+,-./:;<=>?@[\]^_`{|}~', '0123456789' || repeat(' ', 32)
    )) $$;
-- +goose StatementEnd

-- Refresh stored words only where they can differ. File names have an expression index instead.
UPDATE messages SET text = text WHERE text ~ '[０１２３４５６７８９]';
UPDATE tickets SET title = title WHERE title ~ '[０１２３４５６７８９]' OR description ~ '[０１２３４５６７８９]';
REINDEX INDEX files_words;

-- +goose Down
LOCK TABLE messages, tickets, files IN SHARE ROW EXCLUSIVE MODE;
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

UPDATE messages SET text = text WHERE text ~ '[０１２３４５６７８９]';
UPDATE tickets SET title = title WHERE title ~ '[０１２３４５６７８９]' OR description ~ '[０１２３４５６７８９]';
REINDEX INDEX files_words;

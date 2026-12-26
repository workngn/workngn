-- +goose Up

-- The words of a message, and '@' with the ID of each person and agent that it mentions. Names change, so the
-- search asks for the IDs of those who have a name now. No word of a text or a search ever begins with '@'.
-- The IDs look as in mentions.go.
-- It says "public" because a backup is restored without looking there by itself.
-- +goose StatementBegin
CREATE FUNCTION message_words(text text) RETURNS tsvector
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT public.search_words(regexp_replace(text, '<@agent:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}>', ' ', 'g'))
        || array_to_tsvector(ARRAY(
            SELECT '@' || found[1] FROM regexp_matches(text, '<@(?:person|agent):([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})>', 'g') AS found
        )) $$;
-- +goose StatementEnd

-- A notice mentions nobody, also an agent's answer. This writes the words of all messages anew, and their index.
ALTER TABLE messages ALTER COLUMN words SET EXPRESSION AS (CASE WHEN notice THEN search_words(text) ELSE message_words(text) END);

-- +goose Down
ALTER TABLE messages ALTER COLUMN words SET EXPRESSION AS (search_words(text));
DROP FUNCTION message_words;

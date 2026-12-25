-- +goose Up

-- A conversation of 2 to 8 people is a private channel without a name, so visible_channels hides it
-- from everyone else.
--
-- The key holds the IDs of its people, in order. So the same people always get the same
-- conversation, also if two of them start it at the same moment. Its people never change.
ALTER TABLE channels
    ADD COLUMN direct_key text, -- empty for ordinary channels
    ADD CONSTRAINT channels_direct CHECK (direct_key IS NULL OR (private AND name = '' AND archived_at IS NULL));
CREATE UNIQUE INDEX channels_direct_key ON channels (workspace_id, direct_key) WHERE direct_key IS NOT NULL;

-- Someone who is removed from the workspace keeps their place in a conversation, for when they come
-- back. Until then, a place in a private channel shows them nothing. The check for the workspace
-- already keeps them out, and this is the second lock.
CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid)
LANGUAGE sql STABLE AS $$
    SELECT c.id FROM channels AS c WHERE c.workspace_id = workspace AND (
        NOT c.private OR (
            EXISTS (SELECT 1 FROM channel_members AS m WHERE m.channel_id = c.id AND m.user_id = person)
            AND EXISTS (SELECT 1 FROM members AS w WHERE w.workspace_id = workspace AND w.user_id = person AND w.removed_at IS NULL)
        )
    ) $$;

-- A direct message tells each person once too, also if it mentions them.
DROP INDEX inbox_items_message;
CREATE UNIQUE INDEX inbox_items_message ON inbox_items (workspace_id, message_id, user_id) WHERE kind IN ('mention', 'reply', 'direct');

-- +goose Down
-- Without the key, these would be private channels, and one of the people could add others who then
-- read everything. So this stops if there are any.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM channels WHERE direct_key IS NOT NULL) THEN
        RAISE EXCEPTION 'there are direct messages, and undoing this would let others be added to them';
    END IF;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid)
LANGUAGE sql STABLE AS $$
    SELECT c.id FROM channels AS c WHERE c.workspace_id = workspace AND (
        NOT c.private OR EXISTS (SELECT 1 FROM channel_members AS m WHERE m.channel_id = c.id AND m.user_id = person)
    ) $$;
DROP INDEX inbox_items_message;
CREATE UNIQUE INDEX inbox_items_message ON inbox_items (workspace_id, message_id, user_id) WHERE kind IN ('mention', 'reply');
DROP INDEX channels_direct_key;
ALTER TABLE channels DROP COLUMN direct_key; -- and the check with it

-- +goose Up

-- Only the people in a private channel can see it. It never becomes public again.
ALTER TABLE channels
    ADD COLUMN private boolean NOT NULL DEFAULT false,
    -- Everyone who joins the workspace gets into #general, and is found by this name.
    ADD CONSTRAINT channels_general_is_public CHECK (name <> 'general' OR NOT private),
    DROP CONSTRAINT channels_workspace_id_name_key;

-- Private channels may share a name, because "this name is taken" would give one away.
CREATE UNIQUE INDEX channels_public_name ON channels (workspace_id, name) WHERE NOT private;

-- The one rule for who can see what: every public channel of the workspace, and the private ones that
-- the person is in. Owners get no exception. Every query about channels, and about what is in them,
-- asks this function and never decides itself.
CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid)
LANGUAGE sql STABLE AS $$
    SELECT c.id FROM channels AS c WHERE c.workspace_id = workspace AND (
        NOT c.private OR EXISTS (SELECT 1 FROM channel_members AS m WHERE m.channel_id = c.id AND m.user_id = person)
    ) $$;

-- A change that only one person hears about, for example that they were removed from a private channel.
ALTER TABLE events ADD COLUMN person_id uuid;

-- +goose Down
-- Without this column, everyone would see the private channels. So this stops if there are any.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM channels WHERE private) THEN
        RAISE EXCEPTION 'there are private channels, and undoing this would show them to everyone';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE events DROP COLUMN person_id;
CREATE OR REPLACE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid)
LANGUAGE sql STABLE AS $$ SELECT id FROM channels WHERE workspace_id = workspace $$;
DROP INDEX channels_public_name;
ALTER TABLE channels
    DROP COLUMN private, -- and the check with it
    ADD CONSTRAINT channels_workspace_id_name_key UNIQUE (workspace_id, name);

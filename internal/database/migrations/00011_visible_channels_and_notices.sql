-- +goose Up

-- The one rule for who can see what: the channels of a workspace that a person can see.
-- Every query about channels, and about what is in them, asks this function and never decides itself.
-- Today, everyone in a workspace sees all of its channels. Private channels will change only this rule.
CREATE FUNCTION visible_channels(workspace uuid, person uuid) RETURNS TABLE (channel_id uuid)
LANGUAGE sql STABLE AS $$ SELECT id FROM channels WHERE workspace_id = workspace $$;

-- A notice is a line that Workbench writes, such as "Sam created APP-12". It can't be edited or deleted.
ALTER TABLE messages
    ADD COLUMN notice boolean NOT NULL DEFAULT false,
    ADD CHECK (NOT notice OR (edited_at IS NULL AND deleted_at IS NULL));

-- +goose Down
ALTER TABLE messages DROP COLUMN notice; -- notices become ordinary messages of their writer
DROP FUNCTION visible_channels;

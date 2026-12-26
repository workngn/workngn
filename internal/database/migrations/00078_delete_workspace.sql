-- +goose Up

-- An owner deletes a workspace, and for 30 days any of its owners can bring it back. Until then it only has
-- no members: everybody's removed_at is the same moment as deleted_at. So whatever refuses someone who was
-- removed also refuses everybody here, and whoever has another moment, or none, isn't brought back.
ALTER TABLE workspaces
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN deleted_by uuid REFERENCES users (id),
    ADD COLUMN erasing_at timestamptz, -- the 30 days are over. From here on, it can't come back
    ADD CONSTRAINT workspaces_deleted CHECK ((deleted_at IS NULL) = (deleted_by IS NULL) AND (erasing_at IS NULL OR deleted_at IS NOT NULL));

-- Erasing deletes the workspace's line, and everything else follows. Some lines point at others that go
-- before them, such as a message at its author. Now that can be checked at the end. Everywhere else, each
-- change is still checked at once.
-- +goose StatementBegin
DO $$ DECLARE one record; BEGIN
    FOR one IN SELECT conrelid::regclass AS its_table, conname FROM pg_constraint
        WHERE contype = 'f' AND confdeltype = 'a' AND connamespace = 'public'::regnamespace AND confrelid <> 'users'::regclass
    LOOP
        EXECUTE format('ALTER TABLE %s ALTER CONSTRAINT %I DEFERRABLE INITIALLY IMMEDIATE', one.its_table, one.conname);
    END LOOP;
END $$;
-- +goose StatementEnd

-- For each message or run that goes, the database looks for lines that point at it. Without these, it reads
-- all of them each time.
CREATE INDEX messages_thread ON messages (workspace_id, thread_id) WHERE thread_id IS NOT NULL;
CREATE INDEX read_marks_thread ON read_marks (workspace_id, thread_id) WHERE thread_id IS NOT NULL;
CREATE INDEX runs_continues ON runs (continues_id) WHERE continues_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$ DECLARE one record; BEGIN
    IF EXISTS (SELECT 1 FROM workspaces WHERE deleted_at IS NOT NULL) THEN
        RAISE EXCEPTION 'there are deleted workspaces, and without this nobody could bring them back';
    END IF;
    FOR one IN SELECT conrelid::regclass AS its_table, conname FROM pg_constraint
        WHERE contype = 'f' AND confdeltype = 'a' AND connamespace = 'public'::regnamespace AND confrelid <> 'users'::regclass
    LOOP
        EXECUTE format('ALTER TABLE %s ALTER CONSTRAINT %I NOT DEFERRABLE', one.its_table, one.conname);
    END LOOP;
END $$;
-- +goose StatementEnd
DROP INDEX runs_continues;
DROP INDEX read_marks_thread;
DROP INDEX messages_thread;
ALTER TABLE workspaces
    DROP CONSTRAINT workspaces_deleted,
    DROP COLUMN erasing_at,
    DROP COLUMN deleted_by,
    DROP COLUMN deleted_at;

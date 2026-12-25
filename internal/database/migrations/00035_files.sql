-- +goose Up

-- What people upload. The content isn't here, but in a folder, under the file's ID.
--
-- A line is written before its content and deleted after it. So whatever stops the server, no content
-- is ever left without a line, and the hourly clean-up can finish the rest.
CREATE TABLE files (
    workspace_id uuid NOT NULL,
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    uploader_id  uuid NOT NULL,
    name         text NOT NULL,
    size         bigint NOT NULL CHECK (size >= 0), -- in bytes. It counts for the limit from the start
    type         text CHECK (type IN ('image/png', 'image/jpeg', 'image/gif', 'image/webp', 'application/pdf', 'application/octet-stream')), -- empty until all of it has arrived
    width        integer, -- in pixels, as people see it. Only for a picture
    height       integer,
    message_id   uuid, -- empty until it's sent
    place        integer, -- its place in the message
    created_at   timestamptz NOT NULL DEFAULT now(),
    removed_at   timestamptz, -- nobody can open it any more, and its content is about to go
    FOREIGN KEY (workspace_id, uploader_id) REFERENCES members (workspace_id, user_id),
    -- Not ON DELETE CASCADE: a line that is gone could leave its content behind forever.
    FOREIGN KEY (workspace_id, message_id) REFERENCES messages (workspace_id, id),
    CHECK ((type LIKE 'image/%') = (width > 0 AND height > 0 AND width IS NOT NULL AND height IS NOT NULL)),
    CHECK (message_id IS NULL OR (type IS NOT NULL AND place IS NOT NULL))
);
CREATE INDEX files_in_message ON files (workspace_id, message_id) WHERE message_id IS NOT NULL;
CREATE INDEX files_unsent ON files (uploader_id, created_at) WHERE message_id IS NULL;
CREATE INDEX files_removed ON files (removed_at) WHERE removed_at IS NOT NULL;

-- +goose Down
-- The contents stay in the folder, and nothing would ever delete them. So this stops if there are any.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM files) THEN
        RAISE EXCEPTION 'there are files, and undoing this would lose their names and messages';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE files;

-- +goose Up
ALTER TABLE messages
    ADD COLUMN thread_id uuid, -- the first message of the thread, empty if this isn't a reply
    ADD COLUMN also_in_channel boolean NOT NULL DEFAULT false, -- the reply was also sent to the channel
    ADD FOREIGN KEY (workspace_id, thread_id) REFERENCES messages (workspace_id, id),
    ADD CHECK (thread_id IS NOT NULL OR NOT also_in_channel);

-- What a channel shows. Deleted messages are in it too, because they stay visible while they have replies.
DROP INDEX messages_in_channel;
CREATE INDEX messages_in_channel ON messages (channel_id, number) WHERE thread_id IS NULL OR also_in_channel;

-- The replies of a thread, to read and to count.
CREATE INDEX messages_in_thread ON messages (workspace_id, thread_id, number) WHERE deleted_at IS NULL AND thread_id IS NOT NULL;

-- Who follows a thread. Someone who stops keeps their line, so that the next reply doesn't add them again.
CREATE TABLE thread_followers (
    workspace_id uuid NOT NULL,
    thread_id    uuid NOT NULL, -- the first message
    user_id      uuid NOT NULL,
    following    boolean NOT NULL,
    PRIMARY KEY (workspace_id, thread_id, user_id),
    FOREIGN KEY (workspace_id, thread_id) REFERENCES messages (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id)
);

-- +goose Down
-- Replies become ordinary messages in their channel.
DROP TABLE thread_followers;
DROP INDEX messages_in_thread;
DROP INDEX messages_in_channel;
ALTER TABLE messages DROP COLUMN also_in_channel, DROP COLUMN thread_id;
CREATE INDEX messages_in_channel ON messages (channel_id, number) WHERE deleted_at IS NULL;

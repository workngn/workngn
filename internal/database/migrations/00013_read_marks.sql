-- +goose Up

-- How far each person has read: every message of the channel or thread up to this number.
-- A mark only moves forward, so a slow device can't make old messages new again.
CREATE TABLE read_marks (
    workspace_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    channel_id   uuid NOT NULL,
    thread_id    uuid, -- the first message of a thread, empty for the channel itself
    read_to      bigint NOT NULL,
    UNIQUE NULLS NOT DISTINCT (workspace_id, user_id, channel_id, thread_id),
    FOREIGN KEY (workspace_id, channel_id) REFERENCES channels (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, thread_id) REFERENCES messages (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);

-- The threads that a person follows, to look for new replies.
CREATE INDEX thread_followers_person ON thread_followers (workspace_id, user_id) WHERE following;

-- Everything written before this update counts as read.
INSERT INTO read_marks (workspace_id, user_id, channel_id, read_to)
SELECT m.workspace_id, m.user_id, m.channel_id, w.last_number
FROM channel_members AS m JOIN workspaces AS w ON w.id = m.workspace_id;
INSERT INTO read_marks (workspace_id, user_id, channel_id, thread_id, read_to)
SELECT f.workspace_id, f.user_id, first.channel_id, f.thread_id, w.last_number
FROM thread_followers AS f
JOIN messages AS first ON first.workspace_id = f.workspace_id AND first.id = f.thread_id
JOIN workspaces AS w ON w.id = f.workspace_id
WHERE f.following;

-- +goose Down
DROP INDEX thread_followers_person;
DROP TABLE read_marks;

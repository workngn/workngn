-- +goose Up

ALTER TABLE tickets
    ADD COLUMN priority text NOT NULL DEFAULT 'none' CHECK (priority IN ('none', 'low', 'medium', 'high', 'urgent')),
    ADD COLUMN assignee_id uuid, -- empty if it's nobody's
    ADD COLUMN version integer NOT NULL DEFAULT 1, -- goes up with every change, so a page can tell which of two answers is newer
    ADD COLUMN description_version integer NOT NULL DEFAULT 1, -- goes up when the description changes, so nobody overwrites one they haven't seen
    ADD COLUMN finished_at timestamptz, -- when it became done or cancelled, empty while it's open
    ADD FOREIGN KEY (workspace_id, assignee_id) REFERENCES members (workspace_id, user_id);

-- Who changed which field of a ticket, and when. Lines are only added.
CREATE TABLE ticket_changes (
    workspace_id uuid NOT NULL,
    ticket_id    uuid NOT NULL,
    number       integer NOT NULL, -- counts the changes of one ticket
    person_id    uuid NOT NULL,
    field        text NOT NULL CHECK (field IN ('title', 'description', 'status', 'priority', 'assignee')),
    old_value    text, -- an assignee is a person's ID. Empty for nobody, and always for a description:
    new_value    text, -- a password that was pasted by mistake must not stay here
    changed_at   timestamptz NOT NULL DEFAULT clock_timestamp(), -- now() would be when the change began to wait for others
    PRIMARY KEY (workspace_id, ticket_id, number),
    CHECK (field <> 'description' OR (old_value IS NULL AND new_value IS NULL)),
    FOREIGN KEY (workspace_id, ticket_id) REFERENCES tickets (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, person_id) REFERENCES members (workspace_id, user_id)
);

-- +goose Down
DROP TABLE ticket_changes;
ALTER TABLE tickets
    DROP COLUMN priority,
    DROP COLUMN assignee_id,
    DROP COLUMN version,
    DROP COLUMN description_version,
    DROP COLUMN finished_at;

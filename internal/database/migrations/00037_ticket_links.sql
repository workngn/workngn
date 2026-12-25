-- +goose Up

-- How tickets belong together. "ticket_id blocks other_id", or "ticket_id is the parent of other_id".
-- That a ticket is blocked isn't stored: it is, while an open one blocks it.
CREATE TABLE ticket_links (
    workspace_id uuid NOT NULL,
    ticket_id    uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('blocks', 'parent', 'relates')),
    other_id     uuid NOT NULL,
    PRIMARY KEY (workspace_id, ticket_id, kind, other_id),
    CHECK (ticket_id <> other_id),
    CHECK (kind <> 'relates' OR ticket_id < other_id), -- it has no direction, so it's there only once
    FOREIGN KEY (workspace_id, ticket_id) REFERENCES tickets (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, other_id) REFERENCES tickets (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ticket_links_other ON ticket_links (workspace_id, other_id, kind);
CREATE UNIQUE INDEX ticket_links_one_parent ON ticket_links (workspace_id, other_id) WHERE kind = 'parent';

-- A link is in the history of both tickets. Its value is the other ticket's ID, and never its name,
-- because not everyone may see that one.
ALTER TABLE ticket_changes
    DROP CONSTRAINT ticket_changes_field_check,
    ADD CONSTRAINT ticket_changes_field_check CHECK (field IN ('title', 'description', 'status', 'priority', 'assignee',
        'blocks', 'blocked_by', 'relates_to', 'parent', 'sub_ticket',
        'labels')); -- labels come with the next migration

-- +goose Down
DELETE FROM ticket_changes WHERE field IN ('blocks', 'blocked_by', 'relates_to', 'parent', 'sub_ticket');
ALTER TABLE ticket_changes
    DROP CONSTRAINT ticket_changes_field_check,
    ADD CONSTRAINT ticket_changes_field_check CHECK (field IN ('title', 'description', 'status', 'priority', 'assignee'));
DROP TABLE ticket_links;

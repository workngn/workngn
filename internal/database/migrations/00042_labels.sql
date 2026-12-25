-- +goose Up

-- A label has a name and a color, and belongs to one project.
CREATE TABLE labels (
    workspace_id uuid NOT NULL,
    id           uuid NOT NULL, -- chosen by the page, so that trying again creates nothing twice
    project_id   uuid NOT NULL,
    name         text NOT NULL,
    color        text NOT NULL CHECK (color IN ('gray', 'blue', 'teal', 'olive', 'brown', 'pink', 'purple')),
    PRIMARY KEY (workspace_id, id),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX labels_name ON labels (workspace_id, project_id, lower(name)); -- "Bug" and "bug" would only confuse

CREATE TABLE ticket_labels (
    workspace_id uuid NOT NULL,
    ticket_id    uuid NOT NULL,
    label_id     uuid NOT NULL,
    PRIMARY KEY (workspace_id, ticket_id, label_id),
    FOREIGN KEY (workspace_id, ticket_id) REFERENCES tickets (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, label_id) REFERENCES labels (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX ticket_labels_label ON ticket_labels (workspace_id, label_id);

-- In the history, a label is the name that it had then. So the line still says something once it's deleted.
-- 00037 already allows the word "labels" there.

-- +goose Down
DELETE FROM ticket_changes WHERE field = 'labels';
DROP TABLE ticket_labels;
DROP TABLE labels;

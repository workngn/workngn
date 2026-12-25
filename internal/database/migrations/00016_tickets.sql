-- +goose Up

CREATE TABLE tickets (
    workspace_id uuid NOT NULL,
    id           uuid NOT NULL, -- chosen by the page, so that trying again creates nothing twice
    project_id   uuid NOT NULL,
    number       integer NOT NULL, -- APP-12 has 12. It comes from projects.last_ticket
    title        text NOT NULL,
    description  text NOT NULL, -- empty if there is none
    status       text NOT NULL DEFAULT 'todo' CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review', 'done', 'cancelled')),
    creator_id   uuid NOT NULL,
    thread_id    uuid NOT NULL, -- the first message of the ticket's thread
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id),
    UNIQUE (workspace_id, project_id, number),
    UNIQUE (workspace_id, thread_id), -- a thread has only one ticket
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, thread_id) REFERENCES messages (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, creator_id) REFERENCES members (workspace_id, user_id)
);

-- +goose Down
DROP TABLE tickets;

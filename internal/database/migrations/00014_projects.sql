-- +goose Up

-- A project is a set of tickets. Whoever can see its home channel can see the project.
CREATE TABLE projects (
    id              uuid NOT NULL, -- chosen by the page, so that trying again creates nothing twice
    workspace_id    uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name            text NOT NULL,
    prefix          text NOT NULL CHECK (prefix ~ '^[A-Z]{2,6}$'), -- the start of ticket numbers, such as APP
    home_channel_id uuid NOT NULL, -- never changes
    last_ticket     integer NOT NULL DEFAULT 0, -- the number of the newest ticket
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, id), -- not only id, so nobody notices the projects of other workspaces
    UNIQUE (workspace_id, prefix), -- APP-12 must mean one ticket
    FOREIGN KEY (workspace_id, home_channel_id) REFERENCES channels (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX projects_home_channel ON projects (home_channel_id);

-- +goose Down
DROP TABLE projects;

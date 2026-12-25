-- +goose Up

-- A skill is a text that agents can get, such as "how we write database changes". Everyone in the
-- workspace can read and edit it. It gives nobody a right.
CREATE TABLE skills (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    id           uuid PRIMARY KEY, -- made by the page, so a second try is the same skill
    name         text NOT NULL CHECK (name ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(name) <= 64), -- also the name of a folder. It never changes
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz, -- empty while it is in use. A skill is never deleted
    UNIQUE (workspace_id, id),
    UNIQUE (workspace_id, name)
);

-- Every edit adds a version, and none is ever changed: an agent keeps the one that its owner accepted.
CREATE TABLE skill_versions (
    workspace_id  uuid NOT NULL,
    skill_id      uuid NOT NULL,
    number        integer NOT NULL CHECK (number > 0),
    description   text NOT NULL, -- one sentence that says when to use it
    instructions  text NOT NULL,
    author_id     uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    source        text NOT NULL DEFAULT '', -- where it was imported from, as the person's page said it
    restored_from integer, -- the earlier version with the same content
    PRIMARY KEY (skill_id, number),
    UNIQUE (workspace_id, skill_id, number),
    FOREIGN KEY (workspace_id, skill_id) REFERENCES skills (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, author_id) REFERENCES members (workspace_id, user_id),
    FOREIGN KEY (skill_id, restored_from) REFERENCES skill_versions (skill_id, number)
);

-- What belongs to a version besides its instructions. Only text.
CREATE TABLE skill_files (
    workspace_id uuid NOT NULL,
    skill_id     uuid NOT NULL,
    number       integer NOT NULL,
    path         text NOT NULL, -- with "/", from the skill's own folder
    text         text NOT NULL,
    PRIMARY KEY (skill_id, number, path),
    FOREIGN KEY (workspace_id, skill_id, number) REFERENCES skill_versions (workspace_id, skill_id, number) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE skill_files;
DROP TABLE skill_versions;
DROP TABLE skills;

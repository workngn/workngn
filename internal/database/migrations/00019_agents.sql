-- +goose Up

-- Agents point at their computer together with its owner and its workspace. So the database itself
-- refuses to put an agent on someone else's computer, or on one in another workspace.
ALTER TABLE computers ADD CONSTRAINT computers_whose UNIQUE (workspace_id, user_id, id);

-- An agent is nobody: it has no account, no role and no line in members. What it is doing right now,
-- such as "online", is never stored.
CREATE TABLE agents (
    id           uuid PRIMARY KEY, -- made by the page, so a second try is the same agent
    workspace_id uuid NOT NULL,
    owner_id     uuid NOT NULL, -- the person it belongs to. It never changes
    computer_id  uuid NOT NULL, -- the last one the owner chose. It may be disconnected by now
    name         text NOT NULL,
    instructions text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    archived_at  timestamptz, -- empty while it is in use. An agent is never deleted
    FOREIGN KEY (workspace_id, owner_id, computer_id) REFERENCES computers (workspace_id, user_id, id) ON DELETE CASCADE
);
-- One person can't have two with the same name, also when one is archived. Two people can.
CREATE UNIQUE INDEX agents_name ON agents (workspace_id, owner_id, lower(name));

-- +goose Down
DROP TABLE agents;
ALTER TABLE computers DROP CONSTRAINT computers_whose;

-- +goose Up

ALTER TABLE agents ADD CONSTRAINT agents_where UNIQUE (workspace_id, id);

-- Who may use an agent besides its owner. Both belong to the same workspace. Someone who is removed
-- from it loses these lines, so the permission doesn't come back with them.
CREATE TABLE agent_users (
    workspace_id uuid NOT NULL,
    agent_id     uuid NOT NULL,
    user_id      uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, user_id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
CREATE INDEX agent_users_user ON agent_users (workspace_id, user_id);

-- +goose Down
DROP TABLE agent_users;
ALTER TABLE agents DROP CONSTRAINT agents_where;

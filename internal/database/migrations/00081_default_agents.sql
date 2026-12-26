-- +goose Up

-- Whether the owner lets agents use the tool there. NULL if the computer's runner doesn't say it.
ALTER TABLE computer_coding_tools ADD COLUMN connected boolean;

-- The agent that a person wants suggested first. It says nothing about whether they may still use it, so whoever
-- reads it asks for that too.
CREATE TABLE default_agents (
    workspace_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    agent_id     uuid NOT NULL,
    PRIMARY KEY (workspace_id, user_id),
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX default_agents_agent ON default_agents (workspace_id, agent_id);

-- +goose Down
DROP TABLE default_agents;
ALTER TABLE computer_coding_tools DROP COLUMN connected;

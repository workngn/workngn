-- +goose Up

-- Which skills an agent has, and which version its owner said yes to. A newer version changes nothing
-- here until the owner accepts it.
CREATE TABLE agent_skills (
    workspace_id uuid NOT NULL,
    agent_id     uuid NOT NULL,
    skill_id     uuid NOT NULL,
    number       integer NOT NULL,
    accepted_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, skill_id),
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, skill_id, number) REFERENCES skill_versions (workspace_id, skill_id, number) ON DELETE CASCADE
);
CREATE INDEX agent_skills_skill ON agent_skills (skill_id);

-- +goose Down
DROP TABLE agent_skills;

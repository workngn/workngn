-- +goose Up

-- A secret belongs to an agent on one computer. Both are named together, so the database itself
-- refuses to move an agent that still has secrets. Whoever moves it must delete them first.
ALTER TABLE agents ADD CONSTRAINT agents_on_computer UNIQUE (workspace_id, id, computer_id);

-- What an agent may use at one website, such as a key to publish packages. Only its owner enters it,
-- and nobody can read it again.
CREATE TABLE agent_secrets (
    workspace_id uuid NOT NULL,
    agent_id     uuid NOT NULL,
    computer_id  uuid NOT NULL,
    name         text NOT NULL, -- such as NPM_TOKEN
    website      text NOT NULL, -- the only one that may get it, such as registry.npmjs.org
    sealed       bytea NOT NULL, -- encrypted with SECRETS_KEY for exactly this line
    changed_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, name),
    FOREIGN KEY (workspace_id, agent_id, computer_id) REFERENCES agents (workspace_id, id, computer_id) ON DELETE CASCADE
);
CREATE INDEX agent_secrets_computer ON agent_secrets (computer_id);

-- +goose Down
DROP TABLE agent_secrets;
ALTER TABLE agents DROP CONSTRAINT agents_on_computer;

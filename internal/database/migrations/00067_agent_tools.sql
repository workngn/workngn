-- +goose Up

-- An owner removed the tool, but runs at work still use it. The line and its key go after the last one.
ALTER TABLE connected_tools ADD COLUMN removed_at timestamptz;
DROP INDEX connected_tools_name;
CREATE UNIQUE INDEX connected_tools_name ON connected_tools (workspace_id, lower(name)) WHERE removed_at IS NULL;

-- The tools that the owner of an agent turned on for it. A new tool belongs to no agent.
CREATE TABLE agent_tools (
    agent_id     uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    tool_id      uuid NOT NULL REFERENCES connected_tools (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    PRIMARY KEY (agent_id, tool_id)
);
CREATE INDEX agent_tools_tool ON agent_tools (tool_id);

-- Where the owner of an agent is stricter than the workspace. Always the stricter level counts. These stay
-- when the tool is turned off for the agent, so that turning it on again allows nothing new.
CREATE TABLE agent_tool_limits (
    agent_id     uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    tool_id      uuid NOT NULL REFERENCES connected_tools (id) ON DELETE CASCADE,
    action       text NOT NULL,
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    level        text NOT NULL CHECK (level IN ('approval', 'blocked')),
    PRIMARY KEY (agent_id, tool_id, action)
);
CREATE INDEX agent_tool_limits_tool ON agent_tool_limits (tool_id);

-- The tools that the starter's yes was about. The tool can go away, so nothing here points at it.
CREATE TABLE run_tools (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    tool_id      uuid NOT NULL,
    name         text NOT NULL, -- what people called it then
    opened_at    timestamptz, -- when the run's computer first asked for it. From then on, the run keeps it
    taken_away   boolean NOT NULL DEFAULT false, -- it was removed or turned off before that
    older        boolean NOT NULL DEFAULT false, -- it speaks an older version of the protocol
    PRIMARY KEY (run_id, tool_id)
);
CREATE INDEX run_tools_tool ON run_tools (tool_id);

-- What the tool could do right before the agent started. A run calls nothing else.
CREATE TABLE run_tool_actions (
    run_id  uuid NOT NULL,
    tool_id uuid NOT NULL,
    name    text NOT NULL,
    fields  jsonb NOT NULL,
    level   text NOT NULL CHECK (level IN ('allowed', 'approval', 'blocked')),
    PRIMARY KEY (run_id, tool_id, name),
    FOREIGN KEY (run_id, tool_id) REFERENCES run_tools (run_id, tool_id) ON DELETE CASCADE
);

-- Every call that an agent wanted, also a refused one. It is written down before it's sent, and never sent
-- twice. There is never a copy of the answer.
CREATE TABLE run_calls (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL CHECK (number > 0), -- counted by the computer, so asking again counts once
    tool_id      uuid NOT NULL,
    tool         text NOT NULL, -- its name
    action       text NOT NULL,
    fields       text NOT NULL, -- exactly what is sent, as JSON
    asked_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at     timestamptz,
    -- "sending" for too long means that our server crashed. Then nobody knows if it happened.
    state        text NOT NULL CHECK (state IN ('refused', 'sending', 'done', 'failed', 'unknown')),
    reason       text NOT NULL DEFAULT '', -- why it was refused
    PRIMARY KEY (run_id, number),
    CHECK ((state = 'refused') = (reason <> '')),
    CHECK ((state = 'sending') = (ended_at IS NULL))
);

-- +goose Down
DROP TABLE run_calls;
DROP TABLE run_tool_actions;
DROP TABLE run_tools;
DROP TABLE agent_tool_limits;
DROP TABLE agent_tools;
DELETE FROM connected_tools WHERE removed_at IS NOT NULL;
DROP INDEX connected_tools_name;
CREATE UNIQUE INDEX connected_tools_name ON connected_tools (workspace_id, lower(name));
ALTER TABLE connected_tools DROP COLUMN removed_at;

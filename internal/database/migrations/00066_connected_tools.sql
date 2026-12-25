-- +goose Up

-- The tools that owners added for the whole workspace. Our server calls them. Only the server's setting
-- SECRETS_KEY opens a key.
CREATE TABLE connected_tools (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    name         text NOT NULL, -- what people call it, such as Sentry
    address      text NOT NULL, -- never changes, because a key and all levels are for exactly this one
    header       text NOT NULL DEFAULT '', -- the header that the key goes into. Empty is the usual one, with "Bearer"
    has_key      boolean NOT NULL,
    sealed_key   bytea NOT NULL, -- encrypted, and tied to this workspace, line, address and header. Also without a key
    key_id       uuid NOT NULL DEFAULT uuidv7(), -- new with each key, so an answer to the old one doesn't count for it
    added_by     uuid NOT NULL, -- who entered the key
    added_at     timestamptz NOT NULL DEFAULT now(), -- when
    checked_at   timestamptz, -- when we last asked for its actions with this key
    problem      text NOT NULL DEFAULT '', -- our own word for what went wrong then, never what the tool said
    left_out     integer NOT NULL DEFAULT 0, -- so many actions can't be used here
    FOREIGN KEY (workspace_id, added_by) REFERENCES members (workspace_id, user_id)
);
CREATE UNIQUE INDEX connected_tools_name ON connected_tools (workspace_id, lower(name));

-- What a tool can do, in its own words. They come from a stranger.
CREATE TABLE connected_tool_actions (
    tool_id     uuid NOT NULL REFERENCES connected_tools (id) ON DELETE CASCADE,
    name        text NOT NULL,
    description text NOT NULL,
    fields      jsonb NOT NULL, -- what it takes, as a JSON schema
    print       text NOT NULL, -- a fingerprint of the three above
    level       text NOT NULL DEFAULT 'approval' CHECK (level IN ('allowed', 'approval', 'blocked')),
    changed     boolean NOT NULL DEFAULT false, -- the tool changed it since an owner chose the level
    offered     boolean NOT NULL DEFAULT true, -- false: the tool doesn't have it now. We keep what an owner chose
    PRIMARY KEY (tool_id, name)
);

-- +goose Down
DROP TABLE connected_tool_actions;
DROP TABLE connected_tools;

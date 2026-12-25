-- +goose Up

-- The AI services that owners connected. Only the server's setting SECRETS_KEY opens a key.
CREATE TABLE ai_services (
    id           uuid PRIMARY KEY DEFAULT uuidv7(),
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    company      text NOT NULL CHECK (company IN ('anthropic', 'openai', 'google', 'compatible')),
    address      text NOT NULL DEFAULT '', -- only for a compatible service
    sealed_key   bytea NOT NULL, -- encrypted, and tied to this workspace, line, company and address
    key_id       uuid NOT NULL DEFAULT uuidv7(), -- new with each key, so a test of the old one doesn't count for it
    added_by     uuid NOT NULL, -- who entered the key
    added_at     timestamptz NOT NULL DEFAULT now(), -- when
    tested_at    timestamptz, -- empty until this key was tested
    test_model   text NOT NULL DEFAULT '', -- empty if the test didn't get as far as asking one
    test_problem text NOT NULL DEFAULT '', -- our own word for what went wrong, never what the service said
    UNIQUE (workspace_id, company, address), -- two owners can't connect the same one twice
    FOREIGN KEY (workspace_id, added_by) REFERENCES members (workspace_id, user_id),
    CHECK ((company = 'compatible') = (address <> ''))
);

-- +goose Down
DROP TABLE ai_services;

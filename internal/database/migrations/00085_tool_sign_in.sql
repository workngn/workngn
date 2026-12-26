-- +goose Up

-- An owner can also sign in at a tool in the browser. Then sealed_key holds what the tool's service gave us for that:
-- the access, the way to renew it, and the addresses that may get them. It's tied to this workspace, line and address.
ALTER TABLE connected_tools
    ADD COLUMN signs_in boolean NOT NULL DEFAULT false,
    ADD COLUMN renewing uuid, -- who renews the access right now. Two at once could lose it
    ADD COLUMN renewing_until timestamptz; -- after that, whoever it was is gone

-- Sign-ins that somebody has begun, until they come back from the tool's service. Each works once.
CREATE TABLE tool_sign_ins (
    state_hash   bytea PRIMARY KEY, -- of the word that the service sends back
    browser_hash bytea NOT NULL, -- of a cookie in the browser that began it
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    tool_id      uuid NOT NULL REFERENCES connected_tools (id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key_id       uuid NOT NULL, -- of the tool at that time. If somebody else was faster, theirs stays
    sealed       bytea NOT NULL, -- encrypted: what is needed to finish it
    expires_at   timestamptz NOT NULL,
    UNIQUE (tool_id, user_id) -- a new one ends the one before
);

-- +goose Down
DROP TABLE tool_sign_ins;
DELETE FROM connected_tools WHERE signs_in; -- the version before this can't use them
ALTER TABLE connected_tools DROP COLUMN signs_in, DROP COLUMN renewing, DROP COLUMN renewing_until;

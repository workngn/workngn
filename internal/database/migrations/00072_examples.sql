-- +goose Up

-- Whose example a new workspace shows, and what they decided about its result. The example itself is only
-- drawn by the page. No project, ticket, message or run belongs to it, so it can't get among real work, and
-- removing it takes away nothing but this line. Workspaces from before have none.
CREATE TABLE examples (
    workspace_id uuid PRIMARY KEY REFERENCES workspaces (id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users (id), -- who made the workspace. Nobody else sees it
    state        text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'accepted', 'sent_back'))
);

-- +goose Down
DROP TABLE examples;

-- +goose Up

-- The kinds of AI help that owners turned on, with the service and the model. A kind without a line is off.
CREATE TABLE ai_uses (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('summaries')),
    service_id   uuid NOT NULL REFERENCES ai_services (id) ON DELETE CASCADE, -- without its service, it's off
    model        text NOT NULL,
    PRIMARY KEY (workspace_id, kind)
);

-- +goose Down
DROP TABLE ai_uses;

-- +goose Up

-- Whether AI help may be turned on in private channels. That alone turns it on nowhere.
ALTER TABLE ai_limits ADD COLUMN private_channels boolean NOT NULL DEFAULT false;

-- Private channels where someone inside turned on a kind of AI help, and the service that they saw then.
-- Without a line, nothing from the channel is sent. When an owner chooses another service, turns the kind
-- off or stops allowing private channels, the lines go, and someone inside has to decide again.
CREATE TABLE ai_channels (
    channel_id   uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('summaries', 'drafts')),
    workspace_id uuid NOT NULL,
    service_id   uuid NOT NULL REFERENCES ai_services (id) ON DELETE CASCADE,
    turned_on_by uuid NOT NULL,
    turned_on_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (channel_id, kind),
    FOREIGN KEY (workspace_id, channel_id) REFERENCES channels (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, turned_on_by) REFERENCES members (workspace_id, user_id)
);
CREATE INDEX ai_channels_workspace ON ai_channels (workspace_id, kind);

-- +goose Down
DROP TABLE ai_channels;
ALTER TABLE ai_limits DROP COLUMN private_channels;

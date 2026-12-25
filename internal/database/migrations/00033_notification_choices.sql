-- +goose Up

-- How someone wants system notifications from a workspace, on all their devices. No line means
-- that all of them come, with their text. The inbox goes on either way. What they want from each channel is in channel_members.
CREATE TABLE notification_choices (
    workspace_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    off          boolean NOT NULL DEFAULT false,
    paused_until timestamptz, -- by the clock of the person's device. A time that is over counts as empty
    hide_text    boolean NOT NULL DEFAULT false, -- say only that there is something
    PRIMARY KEY (workspace_id, user_id),
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE notification_choices;

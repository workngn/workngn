-- +goose Up

-- Who reacted to which message with what. Taking a reaction back deletes its line, and so does deleting the message.
CREATE TABLE reactions (
    workspace_id uuid NOT NULL,
    message_id   uuid NOT NULL,
    emoji        text NOT NULL, -- always one that internal/messages/emoji.txt has, written the same way
    user_id      uuid NOT NULL,
    number       bigint NOT NULL, -- the number of the change that added it. The page shows them in this order
    PRIMARY KEY (workspace_id, message_id, emoji, user_id),
    FOREIGN KEY (workspace_id, message_id) REFERENCES messages (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, user_id) REFERENCES members (workspace_id, user_id)
);

-- +goose Down
DROP TABLE reactions;

-- +goose Up

-- What whoever made a link wrote for the people who open it. Links from before have nothing.
ALTER TABLE invitations ADD COLUMN welcome text NOT NULL DEFAULT '' CHECK (char_length(welcome) <= 200);

-- +goose Down
ALTER TABLE invitations DROP COLUMN welcome;

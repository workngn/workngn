-- +goose Up

-- A quiet notice, such as "Bo joined", is there to read but is nobody's news: it never counts as unread.
ALTER TABLE messages
    ADD COLUMN quiet boolean NOT NULL DEFAULT false,
    ADD CHECK (notice OR NOT quiet);

-- +goose Down
ALTER TABLE messages DROP COLUMN quiet;

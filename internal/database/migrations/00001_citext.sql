-- citext is text that ignores capital letters, so Ana@x.com and ana@x.com are one account.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

-- +goose Down
DROP EXTENSION IF EXISTS citext;

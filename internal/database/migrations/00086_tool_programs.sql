-- +goose Up

-- Some services only let in programs that somebody registered there. Then an owner enters what they got for that: a
-- name, and usually a secret. Both are encrypted together with the one service that may get them.
ALTER TABLE connected_tools ADD COLUMN sealed_program bytea;

-- +goose Down
ALTER TABLE connected_tools DROP COLUMN sealed_program;

-- +goose Up

-- Somebody who deletes their account leaves only this line, so that what they wrote still has an author. It has
-- another name then, and nothing to sign in with.
ALTER TABLE users
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN former_names text[] NOT NULL DEFAULT '{}', -- the newest 20. Notices still have these, until the account is deleted
    DROP CONSTRAINT users_can_sign_in,
    ADD CONSTRAINT users_can_sign_in CHECK (CASE WHEN deleted_at IS NULL THEN email IS NOT NULL OR on_this_computer ELSE email IS NULL AND NOT on_this_computer END);

-- +goose Down
-- It fails once somebody has deleted their account, because the version before this can't have a person like that.
ALTER TABLE users
    DROP CONSTRAINT users_can_sign_in,
    ADD CONSTRAINT users_can_sign_in CHECK (email IS NOT NULL OR on_this_computer),
    DROP COLUMN deleted_at, DROP COLUMN former_names;

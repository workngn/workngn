-- +goose Up

-- On somebody's own computer, a name is enough for the first account. The app opens it, until the person adds an
-- email address and a password. Both come together, and nobody else can be without them.
ALTER TABLE users
    ALTER COLUMN email DROP NOT NULL,
    ALTER COLUMN password_hash DROP NOT NULL,
    ADD COLUMN on_this_computer boolean NOT NULL DEFAULT false, -- the app on the server's own computer may open it
    ADD CONSTRAINT users_email_and_password CHECK ((email IS NULL) = (password_hash IS NULL)),
    ADD CONSTRAINT users_can_sign_in CHECK (email IS NOT NULL OR on_this_computer);
CREATE UNIQUE INDEX users_one_on_this_computer ON users (on_this_computer) WHERE on_this_computer;

-- +goose Down
-- It fails while somebody has only a name, because nothing may delete their account.
ALTER TABLE users
    ALTER COLUMN email SET NOT NULL,
    ALTER COLUMN password_hash SET NOT NULL;
DROP INDEX users_one_on_this_computer;
ALTER TABLE users
    DROP CONSTRAINT users_can_sign_in,
    DROP CONSTRAINT users_email_and_password,
    DROP COLUMN on_this_computer;

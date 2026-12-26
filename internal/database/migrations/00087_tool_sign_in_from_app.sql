-- +goose Up

-- A sign-in at a tool can also begin in the desktop app. The person signs in with their own browser, which isn't
-- signed in here. So it only brings the service's answer, and hands a word to the app on the same computer. With that
-- word, the app that began it finishes it.
ALTER TABLE tool_sign_ins
    ADD COLUMN app text NOT NULL DEFAULT '', -- which app, as in its links, or empty for a browser
    ADD COLUMN handover_hash bytea UNIQUE, -- of the word. Missing until the browser has come back
    ADD COLUMN answer bytea; -- encrypted: what the service said

-- +goose Down
DELETE FROM tool_sign_ins WHERE app <> '';
ALTER TABLE tool_sign_ins DROP COLUMN app, DROP COLUMN handover_hash, DROP COLUMN answer;

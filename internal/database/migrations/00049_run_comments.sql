-- +goose Up

-- What people say about the result of a run. It reaches an agent only if someone who may use it sends it.
CREATE TABLE run_comments (
    id           uuid PRIMARY KEY, -- from the page, so trying again never writes a second one
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    author_id    uuid NOT NULL REFERENCES users (id),
    file         text NOT NULL DEFAULT '', -- empty if it's about the whole result
    side         text NOT NULL DEFAULT '' CHECK (side IN ('', 'old', 'new')),
    line         integer NOT NULL DEFAULT 0,
    quote        text NOT NULL DEFAULT '', -- a copy of the line. It goes away together with the changes
    text         text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    changed      boolean NOT NULL DEFAULT false,
    sent_with    uuid REFERENCES runs (id) ON DELETE SET NULL, -- the newest run that it was sent with
    CHECK ((file = '') = (side = '') AND (file = '') = (line = 0))
);
CREATE INDEX run_comments_of_run ON run_comments (run_id, created_at, id);
CREATE INDEX run_comments_sent_with ON run_comments (sent_with);

-- A follow-up run goes on with the work of an earlier one.
ALTER TABLE runs ADD COLUMN continues_id uuid REFERENCES runs (id);

ALTER TABLE run_parts
    ADD COLUMN comment_id uuid,
    ADD COLUMN place jsonb, -- of a comment on a line, see CommentPlace in internal/runs
    DROP CONSTRAINT run_parts_kind_check,
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer', 'comment')),
    DROP CONSTRAINT run_parts_whose,
    ADD CONSTRAINT run_parts_whose CHECK (
        (kind = 'answer') = (question IS NOT NULL) AND (kind = 'comment') = (comment_id IS NOT NULL)
        AND (kind IN ('message', 'answer', 'comment')) = (sent_at IS NOT NULL)
        AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);

-- +goose Down
DELETE FROM run_parts WHERE kind = 'comment';
ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_whose, DROP CONSTRAINT run_parts_kind_check, DROP COLUMN comment_id, DROP COLUMN place,
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer')),
    ADD CONSTRAINT run_parts_whose CHECK (
        (kind = 'answer') = (question IS NOT NULL) AND (kind IN ('message', 'answer')) = (sent_at IS NOT NULL)
        AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);
ALTER TABLE runs DROP COLUMN continues_id;
DROP TABLE run_comments;

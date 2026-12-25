-- +goose Up

-- An agent also gets the tickets that are linked to its own, and the project's own file with rules, such as
-- CLAUDE.md. The computer reads that file and sends it before the agent starts.
ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_kind_check, DROP CONSTRAINT run_parts_whose,
    ADD COLUMN linked_id uuid, -- the linked ticket. Its readers are checked again each time
    ADD COLUMN about text NOT NULL DEFAULT '', -- what the linked ticket is to this one, or the file's name
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer', 'comment', 'sent', 'linked', 'project')),
    ADD CONSTRAINT run_parts_whose CHECK (
        (kind = 'answer') = (question IS NOT NULL) AND (kind = 'comment') = (comment_id IS NOT NULL)
        AND (kind = 'linked') = (linked_id IS NOT NULL) AND (kind IN ('linked', 'project')) = (about <> '')
        AND (kind IN ('message', 'answer', 'comment', 'sent')) = (sent_at IS NOT NULL)
        AND (kind = 'sent' OR heard_at IS NULL)
        AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'sent' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);
CREATE UNIQUE INDEX run_parts_one_project ON run_parts (run_id) WHERE kind = 'project';

-- +goose Down
DELETE FROM run_parts WHERE kind IN ('linked', 'project');
DROP INDEX run_parts_one_project;
ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_kind_check, DROP CONSTRAINT run_parts_whose, DROP COLUMN linked_id, DROP COLUMN about,
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer', 'comment', 'sent')),
    ADD CONSTRAINT run_parts_whose CHECK (
        (kind = 'answer') = (question IS NOT NULL) AND (kind = 'comment') = (comment_id IS NOT NULL)
        AND (kind IN ('message', 'answer', 'comment', 'sent')) = (sent_at IS NOT NULL)
        AND (kind = 'sent' OR heard_at IS NULL)
        AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'sent' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);

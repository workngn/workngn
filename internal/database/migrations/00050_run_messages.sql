-- +goose Up

-- What a person sent to an agent while its run was open. It's a part of the text that the agent got, once
-- the agent has it.
ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_kind_check, DROP CONSTRAINT run_parts_whose,
    ADD COLUMN heard_at timestamptz, -- when the agent had it. Only for "sent"
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer', 'comment', 'sent')),
    ADD CONSTRAINT run_parts_whose CHECK (
        (kind = 'answer') = (question IS NOT NULL) AND (kind = 'comment') = (comment_id IS NOT NULL)
        AND (kind IN ('message', 'answer', 'comment', 'sent')) = (sent_at IS NOT NULL)
        AND (kind = 'sent' OR heard_at IS NULL)
        AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'sent' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);

-- +goose Down
DELETE FROM run_parts WHERE kind = 'sent';
ALTER TABLE run_parts
    DROP CONSTRAINT run_parts_kind_check, DROP CONSTRAINT run_parts_whose, DROP COLUMN heard_at,
    ADD CONSTRAINT run_parts_kind_check CHECK (kind IN ('instructions', 'title', 'description', 'message', 'answer', 'comment')),
    ADD CONSTRAINT run_parts_whose CHECK (
        (kind = 'answer') = (question IS NOT NULL) AND (kind = 'comment') = (comment_id IS NOT NULL)
        AND (kind IN ('message', 'answer', 'comment')) = (sent_at IS NOT NULL)
        AND CASE kind WHEN 'message' THEN message_id IS NOT NULL WHEN 'answer' THEN true ELSE message_id IS NULL END);

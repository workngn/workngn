-- +goose Up

-- An agent can also ask for one call of a connected tool. The call is stored exactly as it would be sent, and
-- only that is sent after a yes, once. "text" is then only the names of the tool and the action.
ALTER TABLE run_questions
    ADD COLUMN call integer, -- the number of that call
    DROP CONSTRAINT run_questions_kind_check, DROP CONSTRAINT run_questions_command, DROP CONSTRAINT run_questions_decided,
    ADD CONSTRAINT run_questions_kind_check CHECK (kind IN ('question', 'command', 'action')),
    ADD CONSTRAINT run_questions_command CHECK ((kind <> 'question') = (until IS NOT NULL)),
    ADD CONSTRAINT run_questions_call CHECK ((kind = 'action') = (call IS NOT NULL)),
    ADD CONSTRAINT run_questions_decided CHECK (
        (decision IS NULL) = (decided_at IS NULL) AND (decision IS NULL) = (decided_by = '')
        AND (decision IS NULL OR kind <> 'question' AND decided_at < until) AND (kind <> 'action' OR decision IS DISTINCT FROM 'run'));

ALTER TABLE run_calls
    ADD COLUMN print text NOT NULL DEFAULT '', -- the fingerprint of the action that a person was asked about
    ADD COLUMN sent_at timestamptz, -- if that was later than asked_at
    DROP CONSTRAINT run_calls_state_check, DROP CONSTRAINT run_calls_check1,
    ADD CONSTRAINT run_calls_state_check CHECK (state IN ('refused', 'asked', 'sending', 'done', 'failed', 'unknown')),
    ADD CONSTRAINT run_calls_check1 CHECK ((state IN ('asked', 'sending')) = (ended_at IS NULL));

-- +goose Down
UPDATE runs SET state = 'interrupted', ended_at = now() WHERE state = 'paused'
    AND EXISTS (SELECT 1 FROM run_questions AS q WHERE q.run_id = runs.id AND q.kind = 'action');
DELETE FROM run_questions WHERE kind = 'action';
UPDATE run_calls SET state = 'refused', reason = 'approval', ended_at = now() WHERE state = 'asked';
ALTER TABLE run_calls
    DROP COLUMN print, DROP COLUMN sent_at, DROP CONSTRAINT run_calls_state_check, DROP CONSTRAINT run_calls_check1,
    ADD CONSTRAINT run_calls_state_check CHECK (state IN ('refused', 'sending', 'done', 'failed', 'unknown')),
    ADD CONSTRAINT run_calls_check1 CHECK ((state = 'sending') = (ended_at IS NULL));
ALTER TABLE run_questions
    DROP COLUMN call, DROP CONSTRAINT run_questions_kind_check, DROP CONSTRAINT run_questions_command, DROP CONSTRAINT run_questions_decided,
    ADD CONSTRAINT run_questions_kind_check CHECK (kind IN ('question', 'command')),
    ADD CONSTRAINT run_questions_command CHECK ((kind = 'command') = (until IS NOT NULL)),
    ADD CONSTRAINT run_questions_decided CHECK (
        (decision IS NULL) = (decided_at IS NULL) AND (decision IS NULL) = (decided_by = '')
        AND (decision IS NULL OR kind = 'command' AND decided_at < until));

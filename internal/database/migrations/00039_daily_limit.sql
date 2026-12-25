-- +goose Up

-- Agents on this computer have reached its limit for a day. It takes no new run until then. The computer
-- itself decides that and says it with every report. This is only to show it.
ALTER TABLE computers ADD COLUMN paused_until timestamptz;

-- +goose Down
ALTER TABLE computers DROP COLUMN paused_until;

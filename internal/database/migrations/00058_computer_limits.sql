-- +goose Up

-- The most that one run may take on this computer. Its owner chooses that there, and the computer says it with
-- every report. This is only to show it in the question before a start. Without a report, the usual limits count.
ALTER TABLE computers
    ADD COLUMN run_minutes integer CHECK (run_minutes > 0),
    ADD COLUMN run_cost integer CHECK (run_cost > 0); -- in US$

-- +goose Down
ALTER TABLE computers DROP COLUMN run_minutes, DROP COLUMN run_cost;

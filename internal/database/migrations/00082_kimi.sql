-- +goose Up

-- Kimi is one more coding tool. No released runner says that it can work with it, so no agent can have it yet.
ALTER TABLE computer_coding_tools DROP CONSTRAINT computer_coding_tools_tool_check,
    ADD CHECK (tool IN ('claude', 'codex', 'opencode', 'kimi'));
ALTER TABLE agents DROP CONSTRAINT agents_tool_check, ADD CHECK (tool IN ('claude', 'codex', 'opencode', 'kimi'));
ALTER TABLE runs DROP CONSTRAINT runs_tool_check, ADD CHECK (tool IN ('claude', 'codex', 'opencode', 'kimi'));

-- +goose Down
-- This stops if an agent or a run has Kimi. What a computer found is only the last look, and it looks again.
DELETE FROM computer_coding_tools WHERE tool = 'kimi';
ALTER TABLE runs DROP CONSTRAINT runs_tool_check, ADD CHECK (tool IN ('claude', 'codex', 'opencode'));
ALTER TABLE agents DROP CONSTRAINT agents_tool_check, ADD CHECK (tool IN ('claude', 'codex', 'opencode'));
ALTER TABLE computer_coding_tools DROP CONSTRAINT computer_coding_tools_tool_check,
    ADD CHECK (tool IN ('claude', 'codex', 'opencode'));

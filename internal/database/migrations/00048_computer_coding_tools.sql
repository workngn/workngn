-- +goose Up

-- What a computer found for each coding tool when it last looked. As in computer_tools, which keeps Git and
-- the time, there is no room here for a path, a name or a key. "found" means that the program is there, but
-- the runner can't work with it yet and didn't start it.
CREATE TABLE computer_coding_tools (
    computer_id uuid NOT NULL REFERENCES computer_tools (computer_id) ON DELETE CASCADE,
    tool        text NOT NULL CHECK (tool IN ('claude', 'codex', 'opencode')),
    state       text NOT NULL CHECK (state IN ('ready', 'missing', 'tooOld', 'needsPackages', 'unsupported', 'unknown', 'found')),
    version     text NOT NULL, -- empty if we don't know it
    key         text NOT NULL CHECK (key IN ('there', 'missing', 'unknown', 'unsupported')),
    PRIMARY KEY (computer_id, tool)
);
INSERT INTO computer_coding_tools (computer_id, tool, state, version, key)
SELECT computer_id, 'claude', claude, claude_version, key FROM computer_tools;
ALTER TABLE computer_tools DROP COLUMN claude, DROP COLUMN claude_version, DROP COLUMN key;

ALTER TABLE agents ADD COLUMN tool text NOT NULL DEFAULT 'claude' CHECK (tool IN ('claude', 'codex', 'opencode'));

-- +goose Down
ALTER TABLE agents DROP COLUMN tool;
ALTER TABLE computer_tools
    ADD COLUMN claude text NOT NULL DEFAULT 'unknown' CHECK (claude IN ('ready', 'missing', 'tooOld', 'needsPackages', 'unsupported', 'unknown')),
    ADD COLUMN claude_version text NOT NULL DEFAULT '',
    ADD COLUMN key text NOT NULL DEFAULT 'unsupported' CHECK (key IN ('there', 'missing', 'unknown', 'unsupported'));
UPDATE computer_tools AS c SET claude = t.state, claude_version = t.version, key = t.key
FROM computer_coding_tools AS t WHERE t.computer_id = c.computer_id AND t.tool = 'claude' AND t.state <> 'found';
ALTER TABLE computer_tools ALTER COLUMN claude DROP DEFAULT, ALTER COLUMN claude_version DROP DEFAULT;
DROP TABLE computer_coding_tools;

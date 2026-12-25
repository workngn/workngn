-- +goose Up

-- Where a ticket stands in its column of the board. It works like a word in a dictionary: there is always
-- room for one more between two. "C" compares the letters as Go and the page do. See place.go.
ALTER TABLE tickets ADD COLUMN place text COLLATE "C";

-- The tickets that are already there, newest first. Four letters are enough for 456,976 in one column.
UPDATE tickets AS t
SET place = 'nnnn' || chr(97 + r.rank / 17576 % 26) || chr(97 + r.rank / 676 % 26) || chr(97 + r.rank / 26 % 26) || chr(97 + r.rank % 26)
FROM (
    SELECT workspace_id, id, (row_number() OVER (PARTITION BY workspace_id, project_id, status ORDER BY number DESC))::integer AS rank
    FROM tickets
) AS r
WHERE r.workspace_id = t.workspace_id AND r.id = t.id;

ALTER TABLE tickets
    ALTER COLUMN place SET NOT NULL,
    ADD CHECK (place ~ '^[a-z]{8,}$'),
    ADD UNIQUE (workspace_id, project_id, status, place);

-- +goose Down
ALTER TABLE tickets DROP COLUMN place;

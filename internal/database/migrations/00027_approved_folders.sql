-- +goose Up

-- The server's copy of the folders that people approved on their own computers. It is only for
-- showing. The list on the computer decides, and the server never learns a full path.
CREATE TABLE approved_folders (
    computer_id  uuid NOT NULL REFERENCES computers (id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL,
    project_id   uuid NOT NULL,
    approval_id  uuid NOT NULL, -- made by the computer, new for each yes. So a removal never hits a later yes
    folder       text NOT NULL, -- only the last part of the path
    removed_at   timestamptz, -- removed on the page. The line goes away once the computer has done it too
    PRIMARY KEY (computer_id, project_id),
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX approved_folders_project ON approved_folders (workspace_id, project_id);

-- +goose Down
DROP TABLE approved_folders;

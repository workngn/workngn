-- +goose Up

-- The skills that a run's agent gets: exactly the versions that the starter's yes was about.
CREATE TABLE run_skills (
    workspace_id uuid NOT NULL,
    run_id       uuid NOT NULL,
    skill_id     uuid NOT NULL,
    number       integer NOT NULL,
    fetched_at   timestamptz, -- when the run's computer first got it
    taken_away   boolean NOT NULL DEFAULT false, -- the agent didn't have it any more when the computer last asked
    PRIMARY KEY (run_id, skill_id),
    FOREIGN KEY (run_id) REFERENCES runs (id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, skill_id, number) REFERENCES skill_versions (workspace_id, skill_id, number) ON DELETE CASCADE
);
CREATE INDEX run_skills_version ON run_skills (skill_id, number);

-- +goose Down
DROP TABLE run_skills;

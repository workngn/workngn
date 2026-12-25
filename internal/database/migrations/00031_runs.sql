-- +goose Up

-- A ticket is assigned to a person or to an agent, never to both.
ALTER TABLE tickets
    ADD COLUMN agent_id uuid,
    ADD CONSTRAINT tickets_agent FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id),
    ADD CONSTRAINT tickets_one_assignee CHECK (assignee_id IS NULL OR agent_id IS NULL);

-- A run is one try of an agent to do a ticket. Once it has ended, its state never changes again.
CREATE TABLE runs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id  uuid NOT NULL,
    ticket_id     uuid NOT NULL,
    project_id    uuid NOT NULL, -- the ticket's, so a computer gets only work of projects it approved
    number        integer NOT NULL, -- 1 for the ticket's first run
    agent_id      uuid NOT NULL,
    starter_id    uuid NOT NULL,
    state         text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'working', 'finished', 'failed', 'stopped', 'interrupted')),
    reason        text NOT NULL DEFAULT '', -- why it ended, or why it has to stop
    detail        text NOT NULL DEFAULT '', -- one line for people
    most_minutes  integer NOT NULL, -- the limits that the starter said yes to
    most_cost     double precision NOT NULL, -- in US$
    yes_computer_id uuid, -- the computer that the starter said yes to. Empty if the agent had none: then they said yes to the one that its owner chooses, and it's saved here once that has happened. No foreign key, because losing this would allow every computer
    left_out      integer NOT NULL DEFAULT 0, -- older replies that were too much text, see run_parts
    created_at    timestamptz NOT NULL DEFAULT now(),

    computer_id   uuid REFERENCES computers (id) ON DELETE CASCADE, -- the one that took it
    claim         uuid UNIQUE, -- made by the computer, so asking again gives the same run
    asked_start   bigint, -- which question of the computer took it, see Question in internal/runs
    asked_count   bigint,
    taken_at      timestamptz,
    heard_at      timestamptz, -- when the computer last told us that it still works on it
    stop_asked_at timestamptz,
    stop_asked_by uuid REFERENCES users (id), -- empty if it was no person

    told          text NOT NULL DEFAULT 'waiting', -- the last state that the ticket's status followed. If it isn't this one, that is still to do
    log_size      bigint NOT NULL DEFAULT 0, -- in bytes, see run_log
    ended_at      timestamptz,
    reported_at   timestamptz, -- when the computer told us the result. Later than ended_at if it was away
    branch        text NOT NULL DEFAULT '',
    commit_id     text NOT NULL DEFAULT '',
    work          jsonb, -- what else it left behind, see Work in internal/runs
    version       text NOT NULL DEFAULT '', -- of the coding tool
    model         text NOT NULL DEFAULT '',
    cost          double precision NOT NULL DEFAULT 0, -- in US$
    cost_known    boolean NOT NULL DEFAULT false,

    UNIQUE (workspace_id, ticket_id, number),
    CHECK ((computer_id IS NULL) = (claim IS NULL) AND (claim IS NULL) = (taken_at IS NULL) AND (claim IS NULL) = (asked_start IS NULL) AND (claim IS NULL) = (asked_count IS NULL) AND (claim IS NULL) = (heard_at IS NULL)),
    CHECK (CASE state WHEN 'waiting' THEN claim IS NULL WHEN 'working' THEN claim IS NOT NULL ELSE true END),
    CHECK ((state IN ('waiting', 'working')) = (ended_at IS NULL)),
    FOREIGN KEY (workspace_id, ticket_id) REFERENCES tickets (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, project_id) REFERENCES projects (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id, starter_id) REFERENCES members (workspace_id, user_id) ON DELETE CASCADE
);
-- Whatever the code does, a ticket has only one open run, and an agent works on only one.
CREATE UNIQUE INDEX runs_one_open ON runs (workspace_id, ticket_id) WHERE state IN ('waiting', 'working');
CREATE UNIQUE INDEX runs_one_working ON runs (agent_id) WHERE state = 'working';
CREATE INDEX runs_not_told ON runs (id) WHERE told <> state;
CREATE INDEX runs_open_computer ON runs (computer_id) WHERE state = 'working';

-- The text that a run's agent gets, exactly as its starter saw it and said yes to it. If someone changes
-- or deletes the original, the copy here is emptied: it could be a password that was pasted by mistake.
CREATE TABLE run_parts (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL, -- the order
    kind         text NOT NULL CHECK (kind IN ('instructions', 'title', 'description', 'message')),
    message_id   uuid,
    author       text NOT NULL DEFAULT '', -- the name of who wrote a message
    sent_at      timestamptz,
    text         text NOT NULL,
    original     text NOT NULL, -- the MD5 of the original, to see whether it's still the same
    gone         boolean NOT NULL DEFAULT false,
    PRIMARY KEY (run_id, number),
    CHECK ((kind = 'message') = (message_id IS NOT NULL) AND (kind = 'message') = (sent_at IS NOT NULL)),
    CHECK (NOT gone OR text = '')
);

-- What an agent did, line by line, as its computer tells it.
CREATE TABLE run_log (
    workspace_id uuid NOT NULL REFERENCES workspaces (id) ON DELETE CASCADE,
    run_id       uuid NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    number       integer NOT NULL CHECK (number > 0), -- counted by the computer, so sending twice adds nothing
    happened_at  timestamptz NOT NULL, -- by the computer's clock
    kind         text NOT NULL CHECK (kind IN ('said', 'ran', 'output', 'read', 'changed', 'refused', 'note')),
    text         text NOT NULL DEFAULT '',
    file         text NOT NULL DEFAULT '',
    added        integer NOT NULL DEFAULT 0,
    removed      integer NOT NULL DEFAULT 0,
    failed       boolean NOT NULL DEFAULT false,
    cut          boolean NOT NULL DEFAULT false,
    PRIMARY KEY (run_id, number)
);

-- A run moves its ticket too, and then the agent stands in the history, not a person.
ALTER TABLE ticket_changes
    ALTER COLUMN person_id DROP NOT NULL,
    ADD COLUMN agent_id uuid,
    ADD CONSTRAINT ticket_changes_agent FOREIGN KEY (workspace_id, agent_id) REFERENCES agents (workspace_id, id),
    ADD CONSTRAINT ticket_changes_one_author CHECK (num_nonnulls(person_id, agent_id) = 1);

-- +goose Down
DELETE FROM ticket_changes WHERE agent_id IS NOT NULL;
ALTER TABLE ticket_changes DROP COLUMN agent_id, ALTER COLUMN person_id SET NOT NULL;
DROP TABLE run_log;
DROP TABLE run_parts;
DROP TABLE runs;
ALTER TABLE tickets DROP COLUMN agent_id; -- and both rules with it

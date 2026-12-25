-- Integration pages (ADR 0053). Each integration has a direction, or both.
ALTER TABLE config_item ADD COLUMN directions text[] NOT NULL DEFAULT '{}'
        CHECK (directions <@ ARRAY['outgoing','incoming']),
    ADD COLUMN summary text NOT NULL DEFAULT '';

-- What a System Admin publishes for one direction of an integration, one
-- append-only series per part: what is exchanged (definition), with whom and
-- how (party), and when (schedule). integration_id is a config_item or, for
-- an extract saved on its own, a report_copy. No case data, no secrets.
CREATE TABLE integration_revision (
    integration_id text        NOT NULL,
    direction      text        NOT NULL CHECK (direction IN ('outgoing','incoming')),
    part           text        NOT NULL CHECK (part IN ('definition','party','schedule')),
    revision       integer     NOT NULL CHECK (revision > 0),
    body           jsonb       NOT NULL,
    changed_by     uuid        NOT NULL,
    changed_at     timestamptz NOT NULL,
    PRIMARY KEY (integration_id, direction, part, revision)
);

-- When it runs next. due is the scheduled time, kept through the retries.
CREATE TABLE integration_next (
    integration_id text        NOT NULL,
    direction      text        NOT NULL,
    due            timestamptz NOT NULL,
    attempt        integer     NOT NULL CHECK (attempt > 0),
    run_at         timestamptz,            -- null: not scheduled
    PRIMARY KEY (integration_id, direction)
);
CREATE INDEX integration_next_due ON integration_next (run_at) WHERE run_at IS NOT NULL;

-- One row per attempt, append-only. Counts and times only, never content.
CREATE TABLE integration_run (
    integration_id text        NOT NULL,
    direction      text        NOT NULL,
    due            timestamptz NOT NULL,
    attempt        integer     NOT NULL CHECK (attempt > 0),
    started_at     timestamptz NOT NULL,
    finished_at    timestamptz NOT NULL CHECK (finished_at >= started_at),
    succeeded      boolean     NOT NULL,
    records        integer     NOT NULL CHECK (records >= 0),
    problem        text        NOT NULL DEFAULT '' CHECK (problem IN ('','unreachable','timeout','refused')),
    simulated      boolean     NOT NULL,   -- development: nothing was exchanged
    PRIMARY KEY (integration_id, direction, due, attempt)
);

-- The queue database: the API's write-ahead log of accepted commands
-- (ADR 0003). The API inserts a command and acknowledges it once the insert
-- commits; the command processor claims it, commits its effects on the
-- primary, and records the outcome here. This database is its own
-- PostgreSQL instance, never the primary (ADR 0002), and runs with
-- synchronous_commit = on.

-- Commands hash into a fixed number of partitions by their partition key:
-- the case ID, or the filing ID before a case exists. Each partition numbers
-- its commands in acceptance order, and a processor works one partition at a
-- time, in that order, under the partition's advisory lock.
CREATE TABLE command_partition (
    partition        integer PRIMARY KEY CHECK (partition BETWEEN 0 AND 63),
    next_seq         bigint  NOT NULL DEFAULT 1 CHECK (next_seq >= 1),
    -- Raised by each processor that takes the partition over. The primary
    -- refuses commits from an older generation (fencing; see operations.md).
    owner_generation bigint  NOT NULL DEFAULT 0
);

INSERT INTO command_partition (partition) SELECT generate_series(0, 63);

-- The submitted command, exactly as accepted. Append-only: its content,
-- identity, and place in its partition never change. Retention may delete a
-- finished command after the configured window; the durable record of what
-- happened is case_event and audit_entry on the primary.
CREATE TABLE command (
    command_id     uuid        PRIMARY KEY,
    authority      text        NOT NULL CHECK (authority <> '' AND char_length(authority) <= 200), -- the submitting user
    request_id     text        NOT NULL CHECK (request_id <> '' AND char_length(request_id) <= 64), -- chosen by the client, per logical write
    content_sha256 bytea       NOT NULL CHECK (octet_length(content_sha256) = 32),                  -- of the canonical body
    command_type   text        NOT NULL CHECK (command_type ~ '^[a-z][A-Za-z]*(\.[a-z][A-Za-z]*)+$'),
    partition_key  text        NOT NULL CHECK (partition_key <> ''),
    partition      integer     NOT NULL REFERENCES command_partition,
    seq            bigint      NOT NULL CHECK (seq >= 1),
    body           jsonb       NOT NULL CHECK (jsonb_typeof(body) = 'object'), -- { type, target, input }
    correlation_id text        CHECK (char_length(correlation_id) <= 64),
    accepted_at    timestamptz NOT NULL DEFAULT now(),
    -- An identical retry under the same key recovers this command; reuse
    -- with different content is a conflict (ADR 0003).
    UNIQUE (authority, request_id),
    UNIQUE (partition, seq)
);

COMMENT ON TABLE command IS 'Accepted commands, append-only: the write-ahead log of court-record writes (ADR 0003).';

-- Processing metadata, kept apart from the immutable command.
CREATE TABLE command_status (
    command_id      uuid        PRIMARY KEY REFERENCES command ON DELETE CASCADE,
    state           text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'committed', 'rejected', 'dead')),
    attempts        integer     NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),  -- a retry waits until then
    claimed_by      text,                                -- the processor working on it
    claimed_at      timestamptz,
    generation      bigint,                              -- the claim's partition generation
    reason          text        CHECK (char_length(reason) <= 2000), -- a rejection's reason, for the user
    result          jsonb,                               -- outcome details, such as a filing's receipt
    commit_lsn      pg_lsn,                              -- the primary commit, for reading one's own write
    last_error      text        CHECK (char_length(last_error) <= 2000), -- the last failure, for operators
    finished_at     timestamptz,
    CHECK ((state = 'pending') = (finished_at IS NULL)),
    CHECK (state <> 'committed' OR commit_lsn IS NOT NULL),
    CHECK (state <> 'rejected' OR reason IS NOT NULL)
);

CREATE INDEX command_status_pending ON command_status (command_id) WHERE state = 'pending';
CREATE INDEX command_status_dead ON command_status (finished_at) WHERE state = 'dead';

-- A command's content never changes, and a command is removed only once it
-- has finished: a pending or dead command is never discarded silently.
CREATE FUNCTION command_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        RAISE EXCEPTION 'command % is append-only', OLD.command_id USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    IF EXISTS (SELECT 1 FROM command_status WHERE command_id = OLD.command_id AND state IN ('pending', 'dead')) THEN
        RAISE EXCEPTION 'command % is not finished; reconcile it before removing it', OLD.command_id USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN OLD;
END $$;

CREATE TRIGGER command_guard BEFORE UPDATE OR DELETE ON command FOR EACH ROW EXECUTE FUNCTION command_guard();

-- A finished outcome is final.
CREATE FUNCTION command_status_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.state IN ('committed', 'rejected') AND (NEW.state, NEW.reason, NEW.result, NEW.commit_lsn) IS DISTINCT FROM (OLD.state, OLD.reason, OLD.result, OLD.commit_lsn) THEN
        RAISE EXCEPTION 'command % already has its outcome', OLD.command_id USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER command_status_guard BEFORE UPDATE ON command_status FOR EACH ROW EXECUTE FUNCTION command_status_guard();

-- Wake idle processors when a command arrives, and the API when one
-- finishes. Polling is the fallback for both.
CREATE FUNCTION command_notify_ready() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('natcms_command_ready', NEW.partition::text);
    RETURN NULL;
END $$;

CREATE TRIGGER command_notify_ready AFTER INSERT ON command FOR EACH ROW EXECUTE FUNCTION command_notify_ready();

CREATE FUNCTION command_notify_done() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('natcms_command_done', NEW.command_id::text);
    RETURN NULL;
END $$;

CREATE TRIGGER command_notify_done AFTER UPDATE OF state ON command_status FOR EACH ROW
    WHEN (OLD.state = 'pending' AND NEW.state <> 'pending') EXECUTE FUNCTION command_notify_done();

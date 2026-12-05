-- The court record on the primary (docs/database-model.md, the canonical
-- court-domain model). Written only by the command processor, one
-- transaction per command (ADR 0002). Current-state tables sit beside the
-- append-only case_event log; historized attributes follow
-- docs/historization.md.

CREATE EXTENSION IF NOT EXISTS btree_gist;

-- Recorded time on a historized row may only be closed (historization
-- rule 1): every other UPDATE, and every DELETE, is refused.
CREATE FUNCTION historized_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION '% rows are never deleted', TG_TABLE_NAME USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    IF NOT upper_inf(OLD.recorded_during) OR upper_inf(NEW.recorded_during)
       OR lower(NEW.recorded_during) <> lower(OLD.recorded_during)
       OR (to_jsonb(NEW) - 'recorded_during') <> (to_jsonb(OLD) - 'recorded_during') THEN
        RAISE EXCEPTION 'a % row may only have its recorded time closed', TG_TABLE_NAME USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NEW;
END $$;

-- Courts, and the case type versions each has adopted. A published version
-- never changes; its digest identifies what a case pins.
CREATE TABLE court (
    court_id      uuid PRIMARY KEY,
    code          text NOT NULL UNIQUE CHECK (code ~ '^[A-Z][A-Z0-9-]*$'),
    name          text NOT NULL,
    time_zone     text NOT NULL,             -- IANA zone of the court's calendar
    calendar_code text NOT NULL              -- its court calendar in the configuration pack
);

CREATE TABLE case_type_version (
    case_type_version_id uuid        PRIMARY KEY,
    court_id             uuid        NOT NULL REFERENCES court,
    case_type_code       text        NOT NULL,
    version              integer     NOT NULL CHECK (version >= 1),
    practice_area        text        NOT NULL CHECK (practice_area IN ('criminal', 'civil', 'family', 'probate', 'guardianship_conservatorship')),
    effective            daterange   NOT NULL CHECK (NOT isempty(effective)),
    digest               text        NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    definition           jsonb       NOT NULL,   -- the resolved definition
    published_at         timestamptz NOT NULL,
    command_id           uuid        NOT NULL,   -- the audited publication command
    UNIQUE (court_id, case_type_code, version),
    -- Validation check 6: adopted versions of one case type never overlap.
    EXCLUDE USING gist (court_id WITH =, case_type_code WITH =, effective WITH &&)
);

CREATE TRIGGER case_type_version_append_only BEFORE UPDATE OR DELETE ON case_type_version FOR EACH ROW EXECUTE FUNCTION append_only();

-- The person index: a party is one person or organization, across cases.
-- Party records are never merged or deleted to link people (AGENTS.md).
CREATE TABLE party (
    party_id   uuid        PRIMARY KEY,
    kind       text        NOT NULL CHECK (kind IN ('person', 'organization')),
    created_at timestamptz NOT NULL,
    command_id uuid        NOT NULL
);

CREATE TABLE party_name (
    party_name_id   uuid      PRIMARY KEY,
    party_id        uuid      NOT NULL REFERENCES party,
    name_type       text      NOT NULL CHECK (name_type IN ('legal', 'former', 'alias', 'preferred', 'organization')),
    given_names     text,
    family_name     text,
    full_name       text      NOT NULL CHECK (full_name <> '' AND char_length(full_name) <= 300),
    valid_during    daterange NOT NULL CHECK (NOT isempty(valid_during)),
    recorded_during tstzrange NOT NULL CHECK (NOT isempty(recorded_during)),
    source_kind     text      NOT NULL CHECK (source_kind IN ('order', 'filing', 'clerk_entry', 'conversion')),
    source_id       uuid,
    authority       text,
    restriction_id  uuid,
    command_id      uuid      NOT NULL,
    EXCLUDE USING gist (party_id WITH =, valid_during WITH &&, recorded_during WITH &&) WHERE (name_type = 'legal')
);

CREATE INDEX party_name_party ON party_name (party_id);
CREATE TRIGGER party_name_historized BEFORE UPDATE OR DELETE ON party_name FOR EACH ROW EXECUTE FUNCTION historized_guard();
CREATE VIEW party_name_current AS SELECT * FROM party_name WHERE upper_inf(recorded_during);

-- A case. Its state and typed fields are current state; how it got there
-- is case_event. It pins the case type version it was opened under.
CREATE TABLE court_case (
    case_id              uuid        PRIMARY KEY,
    court_id             uuid        NOT NULL REFERENCES court,
    case_type_version_id uuid        NOT NULL REFERENCES case_type_version,
    state                text        NOT NULL,
    revision             integer     NOT NULL CHECK (revision >= 1),
    fields               jsonb       NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(fields) = 'object'),
    filing_id            uuid        REFERENCES filing,  -- the filing that opened it, if any
    opened_at            timestamptz NOT NULL,
    command_id           uuid        NOT NULL
);

-- Court-issued numbers are attributes, scoped by court and series.
CREATE TABLE case_number_series (
    court_id uuid    NOT NULL REFERENCES court,
    series   text    NOT NULL CHECK (series ~ '^[A-Z][A-Z0-9-]*$'),
    year     integer NOT NULL,
    next     integer NOT NULL DEFAULT 1,
    PRIMARY KEY (court_id, series, year)
);

CREATE TABLE case_number (
    case_id   uuid        NOT NULL REFERENCES court_case,
    court_id  uuid        NOT NULL REFERENCES court,
    series    text        NOT NULL,
    number    text        NOT NULL,
    issued_at timestamptz NOT NULL,
    PRIMARY KEY (case_id, series),
    UNIQUE (court_id, series, number)       -- a number is assigned once in its series
);

CREATE TABLE case_caption (
    case_caption_id uuid      PRIMARY KEY,
    case_id         uuid      NOT NULL REFERENCES court_case,
    caption         text      NOT NULL CHECK (caption <> '' AND char_length(caption) <= 500),
    valid_during    daterange NOT NULL CHECK (NOT isempty(valid_during)),
    recorded_during tstzrange NOT NULL CHECK (NOT isempty(recorded_during)),
    source_kind     text      NOT NULL CHECK (source_kind IN ('order', 'filing', 'clerk_entry', 'conversion')),
    source_id       uuid,
    authority       text,
    command_id      uuid      NOT NULL,
    EXCLUDE USING gist (case_id WITH =, valid_during WITH &&, recorded_during WITH &&)
);

CREATE TRIGGER case_caption_historized BEFORE UPDATE OR DELETE ON case_caption FOR EACH ROW EXECUTE FUNCTION historized_guard();
CREATE VIEW case_caption_current AS SELECT * FROM case_caption WHERE upper_inf(recorded_during);

-- A party's participation in a case, in a role of the case type. Each
-- participation is its own row with its own interval.
CREATE TABLE case_participation (
    case_id         uuid        NOT NULL REFERENCES court_case,
    participant_key text        NOT NULL CHECK (participant_key ~ '^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$'), -- the case's own name for them
    role            text        NOT NULL CHECK (role ~ '^[a-z][a-z0-9_]*$'),
    party_id        uuid        NOT NULL REFERENCES party,
    from_at         timestamptz NOT NULL,
    until_at        timestamptz,
    command_id      uuid        NOT NULL,
    PRIMARY KEY (case_id, participant_key, role)
);

-- The workflow history: one row per accepted event, append-only. It
-- records the definition version it ran under.
CREATE TABLE case_event (
    case_event_id        bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    case_id              uuid        NOT NULL REFERENCES court_case,
    revision             integer     NOT NULL,            -- the case's revision after the event
    event_code           text        NOT NULL,
    from_state           text,
    to_state             text        NOT NULL,
    case_type_version_id uuid        NOT NULL REFERENCES case_type_version,
    actor                text        NOT NULL,
    occurred_at          timestamptz NOT NULL,
    outcome              jsonb       NOT NULL,            -- what the engine decided: fields, effects, use cases
    command_id           uuid        NOT NULL,
    UNIQUE (case_id, revision)
);

CREATE TRIGGER case_event_append_only BEFORE UPDATE OR DELETE ON case_event FOR EACH ROW EXECUTE FUNCTION append_only();

-- The docket: what the court entered, numbered per case without gaps.
CREATE TABLE docket_entry (
    case_id        uuid        NOT NULL REFERENCES court_case,
    entry_number   integer     NOT NULL CHECK (entry_number >= 1),
    text           text        NOT NULL CHECK (text <> ''),
    entered_at     timestamptz NOT NULL,
    filed_on       date,                                  -- the legally effective filing date, when it differs
    case_event_id  bigint      NOT NULL REFERENCES case_event,
    command_id     uuid        NOT NULL,
    PRIMARY KEY (case_id, entry_number)
);

CREATE TABLE docket_entry_document (
    case_id             uuid    NOT NULL,
    entry_number        integer NOT NULL,
    document_version_id uuid    NOT NULL REFERENCES document_version,
    PRIMARY KEY (case_id, entry_number, document_version_id),
    FOREIGN KEY (case_id, entry_number) REFERENCES docket_entry
);

CREATE TRIGGER docket_entry_append_only BEFORE UPDATE OR DELETE ON docket_entry FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER docket_entry_document_append_only BEFORE UPDATE OR DELETE ON docket_entry_document FOR EACH ROW EXECUTE FUNCTION append_only();

-- Staff work.
CREATE TABLE task (
    task_id          uuid        PRIMARY KEY,
    case_id          uuid        NOT NULL REFERENCES court_case,
    queue            text        NOT NULL,
    title            text        NOT NULL,
    status           text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done')),
    opened_event_id  bigint      NOT NULL REFERENCES case_event,
    closed_event_id  bigint      REFERENCES case_event,
    CHECK ((status = 'done') = (closed_event_id IS NOT NULL))
);

CREATE INDEX task_open ON task (queue) WHERE status = 'open';

-- Deadlines, with the rule, calendar versions, and trace that produced the
-- due date. An extension or recalculation supersedes; it never rewrites.
CREATE TABLE deadline (
    deadline_id      uuid        PRIMARY KEY,
    case_id          uuid        NOT NULL REFERENCES court_case,
    rule             text        NOT NULL,
    authority        text        NOT NULL,
    responsible_role text,
    due              date        NOT NULL,
    trace            jsonb       NOT NULL,
    status           text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'satisfied', 'superseded')),
    created_event_id bigint      NOT NULL REFERENCES case_event,
    closed_event_id  bigint      REFERENCES case_event,
    superseded_by    uuid        REFERENCES deadline,
    CHECK ((status = 'open') = (closed_event_id IS NULL))
);

-- Disclosure restrictions a rule placed on a field or document, enforced at
-- the point of disclosure.
CREATE TABLE disclosure_restriction (
    restriction_id  uuid        PRIMARY KEY,
    case_id         uuid        NOT NULL REFERENCES court_case,
    rule            text        NOT NULL,
    authority       text        NOT NULL,
    target          text        NOT NULL,
    audience        text[]      NOT NULL,
    effective       tstzrange   NOT NULL,
    case_event_id   bigint      NOT NULL REFERENCES case_event
);

-- Proceedings: a session hosts hearings of several cases; each hearing has
-- its own outcome.
CREATE TABLE calendar_session (
    session_id  uuid        PRIMARY KEY,
    court_id    uuid        NOT NULL REFERENCES court,
    starts_at   timestamptz NOT NULL,
    location    text        NOT NULL,
    judicial_officer uuid   REFERENCES app_user,
    command_id  uuid        NOT NULL
);

CREATE TABLE hearing (
    hearing_id    uuid        PRIMARY KEY,
    session_id    uuid        NOT NULL REFERENCES calendar_session,
    case_id       uuid        NOT NULL REFERENCES court_case,
    purpose       text        NOT NULL,
    continued_from uuid       REFERENCES hearing,   -- the hearing this one continues
    command_id    uuid        NOT NULL,
    UNIQUE (session_id, case_id, purpose)
);

CREATE TABLE hearing_outcome (
    hearing_id    uuid        PRIMARY KEY REFERENCES hearing,
    outcome       text        NOT NULL CHECK (outcome IN ('decided', 'continued', 'vacated', 'held')),
    note          text,
    case_event_id bigint      REFERENCES case_event,
    recorded_at   timestamptz NOT NULL,
    command_id    uuid        NOT NULL
);

-- One filing can be meant for several dockets (a consolidated or related
-- case); each docket's recording attempt and its result are kept apart.
CREATE TABLE filing_recording (
    filing_id      uuid        NOT NULL REFERENCES filing,
    case_id        uuid        NOT NULL REFERENCES court_case,
    attempted_at   timestamptz NOT NULL,
    result         text        NOT NULL CHECK (result IN ('recorded', 'refused')),
    reason         text,
    entry_number   integer,
    command_id     uuid        NOT NULL,
    PRIMARY KEY (filing_id, case_id, attempted_at),
    CHECK ((result = 'recorded') = (entry_number IS NOT NULL)),
    CHECK (result <> 'refused' OR reason IS NOT NULL),
    FOREIGN KEY (case_id, entry_number) REFERENCES docket_entry
);

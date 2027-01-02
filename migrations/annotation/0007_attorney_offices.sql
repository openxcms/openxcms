-- Attorney offices (ADR 0059): the working files of law firms, prosecutors'
-- and defenders' offices, and agencies. They are the offices' own work
-- product, not the court record: they name a court case only by its ID.
--
-- Offices share a database, or one office has a database of its own, from
-- the same tables. Every row names its office, and row security shows and
-- accepts only rows of the office the transaction names (office.id), so an
-- office sees the database as if it were its own. With no office named,
-- there are no rows. FORCE applies it to the tables' owner too.
--
-- The court's own annotation database has these tables too, always empty:
-- its API role has no reason to name an office.

CREATE FUNCTION office_current() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('office.id', true), '')::uuid $$;
CREATE FUNCTION office_user() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('office.user', true), '')::uuid $$;

CREATE TABLE office (
    office_id   uuid        PRIMARY KEY,
    name        text        NOT NULL CHECK (name <> '' AND char_length(name) <= 200),
    next_matter integer     NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    moved_at    timestamptz -- moved to a database of its own: closed here
);

-- What every record of an office has. removed_at hides a record; nothing
-- is deleted. revision refuses a change made to an older copy.
CREATE TABLE office_base (
    record_id  uuid        PRIMARY KEY,
    office_id  uuid        NOT NULL DEFAULT office_current(),
    created_by uuid        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    revision   integer     NOT NULL DEFAULT 1,
    removed_at timestamptz,
    UNIQUE (office_id, record_id)
);

-- People of the office. user_id is their account with the court.
CREATE TABLE office_member (LIKE office_base INCLUDING ALL,
    user_id uuid NOT NULL,
    display_name text NOT NULL,
    role text NOT NULL,
    title text,
    unit text,
    active boolean NOT NULL DEFAULT true,
    UNIQUE (office_id, user_id));

-- People and organizations, each entered once and linked to matters.
CREATE TABLE office_contact (LIKE office_base INCLUDING ALL,
    kind text NOT NULL, name text NOT NULL, aliases text, organization text, email text, phone text, address text,
    language text, birth_date date, identifier text, protected boolean NOT NULL DEFAULT false, pseudonym text,
    do_not_represent boolean NOT NULL DEFAULT false, do_not_represent_reason text, credibility text, note text);

CREATE TABLE office_matter (LIKE office_base INCLUDING ALL,
    number text NOT NULL, title text NOT NULL, practice text NOT NULL, side text NOT NULL, kind text, status text NOT NULL,
    stage text, unit text, weight numeric(5,2) NOT NULL DEFAULT 1 CHECK (weight > 0), priority text NOT NULL DEFAULT 'normal',
    restricted boolean NOT NULL DEFAULT false, court_case_id uuid, other_numbers text, referred_by text, referred_on date,
    opened_on date NOT NULL, closed_on date, outcome text, outcome_reason text, in_custody boolean NOT NULL DEFAULT false,
    file_location text, file_holder uuid, summary text, UNIQUE (office_id, number));
CREATE INDEX office_matter_court ON office_matter (office_id, court_case_id) WHERE court_case_id IS NOT NULL;

-- Records of a matter.
CREATE TABLE office_file (LIKE office_base INCLUDING ALL, matter_id uuid NOT NULL,
    FOREIGN KEY (office_id, matter_id) REFERENCES office_matter (office_id, record_id));

CREATE TABLE office_assignment (LIKE office_file INCLUDING ALL, member uuid NOT NULL, role text NOT NULL, from_on date NOT NULL, to_on date);
CREATE TABLE office_screen (LIKE office_file INCLUDING ALL, member uuid NOT NULL, reason text NOT NULL);
CREATE TABLE office_participant (LIKE office_file INCLUDING ALL, contact uuid NOT NULL, role text NOT NULL, represented_by text,
    notify boolean NOT NULL DEFAULT false, notify_by text, note text);
CREATE TABLE office_related (LIKE office_file INCLUDING ALL, other_matter uuid NOT NULL, relation text NOT NULL);
CREATE TABLE office_charge (LIKE office_file INCLUDING ALL, count_number integer CHECK (count_number > 0), defendant uuid, statute text NOT NULL,
    description text NOT NULL, level text NOT NULL, lead boolean NOT NULL DEFAULT false, referred_as text, incident_on date, incident_place text,
    decision text NOT NULL DEFAULT 'pending', decision_reason text, decided_on date, language text, final_charge text,
    disposition text, disposed_on date, sentence text);
CREATE TABLE office_motion (LIKE office_file INCLUDING ALL, title text NOT NULL, filed_by text NOT NULL, status text NOT NULL, filed_on date,
    response_due date, hearing_on date, ruling text, ruled_on date, assignee uuid);
CREATE TABLE office_event (LIKE office_file INCLUDING ALL, title text NOT NULL, kind text NOT NULL, starts_at timestamptz NOT NULL,
    ends_at timestamptz, location text, attendee uuid, contact uuid, outcome text, note text, CHECK (ends_at > starts_at));
CREATE TABLE office_deadline (LIKE office_file INCLUDING ALL, title text NOT NULL, kind text NOT NULL, trigger_on date, period integer,
    period_unit text, due_on date NOT NULL, basis text, status text NOT NULL DEFAULT 'open', assignee uuid, trace jsonb);
CREATE TABLE office_task (LIKE office_file INCLUDING ALL, title text NOT NULL, kind text NOT NULL, details text, assignee uuid, due_on date,
    priority text NOT NULL DEFAULT 'normal', status text NOT NULL DEFAULT 'open', done_at timestamptz, approval text NOT NULL DEFAULT 'none',
    approval_note text, approved_by uuid, approved_at timestamptz);
CREATE TABLE office_document (LIKE office_file INCLUDING ALL, title text NOT NULL, kind text NOT NULL, folder text,
    status text NOT NULL DEFAULT 'draft', work_product boolean NOT NULL DEFAULT false, protected boolean NOT NULL DEFAULT false, withheld_reason text,
    discoverable text NOT NULL DEFAULT 'undecided', source text, received_on date, redacted_from uuid, version integer NOT NULL DEFAULT 0);
CREATE TABLE office_evidence (LIKE office_file INCLUDING ALL, tag text NOT NULL, description text NOT NULL, kind text NOT NULL, source text,
    received_on date, location text, status text NOT NULL DEFAULT 'held', discoverable text NOT NULL DEFAULT 'undecided', destroy_after date,
    owner uuid, approval text NOT NULL DEFAULT 'none', approved_by uuid, approved_at timestamptz);
CREATE TABLE office_production (LIKE office_file INCLUDING ALL, title text NOT NULL, direction text NOT NULL, contact uuid, requested_on date,
    due_on date, status text NOT NULL DEFAULT 'preparing', method text, sent_on date, acknowledged_on date, note text);
CREATE TABLE office_production_item (LIKE office_file INCLUDING ALL, production uuid NOT NULL, document uuid, evidence uuid, control_number text,
    version integer, sha256 text, CHECK ((document IS NULL) <> (evidence IS NULL)));
CREATE UNIQUE INDEX office_control_number ON office_production_item (office_id, control_number) WHERE control_number IS NOT NULL;
CREATE TABLE office_paper (LIKE office_file INCLUDING ALL, title text NOT NULL, kind text NOT NULL, contact uuid NOT NULL, event uuid, issued_on date,
    method text, status text NOT NULL DEFAULT 'draft', served_on date, served_by text, attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0), note text);
CREATE TABLE office_victim_service (LIKE office_file INCLUDING ALL, contact uuid NOT NULL, service text NOT NULL, provided_on date NOT NULL,
    provider text, referral boolean NOT NULL DEFAULT false, note text);
CREATE TABLE office_restitution (LIKE office_file INCLUDING ALL, contact uuid NOT NULL, owed_by uuid, description text NOT NULL,
    claimed bigint NOT NULL CHECK (claimed >= 0), ordered bigint CHECK (ordered >= 0), paid bigint NOT NULL DEFAULT 0 CHECK (paid >= 0),
    currency text NOT NULL DEFAULT 'USD', due_on date, status text NOT NULL DEFAULT 'claimed');
CREATE TABLE office_condition (LIKE office_file INCLUDING ALL, program text NOT NULL, contact uuid, requirement text NOT NULL, due_on date,
    expires_on date, status text NOT NULL DEFAULT 'open', note text);
CREATE TABLE office_expense (LIKE office_file INCLUDING ALL, category text NOT NULL, payee text NOT NULL, description text,
    amount bigint NOT NULL CHECK (amount >= 0), currency text NOT NULL DEFAULT 'USD', incurred_on date NOT NULL, funding text,
    approval text NOT NULL DEFAULT 'requested', approval_note text, approved_by uuid, approved_at timestamptz, paid_on date);
CREATE TABLE office_time (LIKE office_file INCLUDING ALL, member uuid NOT NULL, worked_on date NOT NULL,
    minutes integer NOT NULL CHECK (minutes BETWEEN 1 AND 1440), category text NOT NULL, note text, billable boolean NOT NULL DEFAULT false, funding text);
CREATE TABLE office_statistic (LIKE office_file INCLUDING ALL, field uuid NOT NULL, value text NOT NULL);
CREATE UNIQUE INDEX office_statistic_once ON office_statistic (office_id, matter_id, field) WHERE removed_at IS NULL;

-- LIKE copies no foreign keys. A record's matter is one of its own office.
DO $$ DECLARE t text; BEGIN
    FOR t IN SELECT table_name FROM information_schema.columns
             WHERE table_schema = current_schema() AND column_name = 'matter_id' AND table_name LIKE 'office\_%' AND table_name <> 'office_file' LOOP
        EXECUTE format('ALTER TABLE %I ADD FOREIGN KEY (office_id, matter_id) REFERENCES office_matter (office_id, record_id)', t);
        EXECUTE format('CREATE INDEX ON %I (office_id, matter_id)', t);
    END LOOP;
END $$;

-- What an office sets up for itself.
CREATE TABLE office_template (LIKE office_base INCLUDING ALL, name text NOT NULL, kind text NOT NULL, practice text, body text NOT NULL);
CREATE TABLE office_offense (LIKE office_base INCLUDING ALL, statute text NOT NULL, description text NOT NULL, level text NOT NULL, language text, UNIQUE (office_id, statute));
CREATE TABLE office_step (LIKE office_base INCLUDING ALL, practice text, side text, stage text, makes text NOT NULL, title text NOT NULL, kind text NOT NULL,
    period integer NOT NULL CHECK (period >= 0), period_unit text NOT NULL, assign_to text, basis text);
CREATE TABLE office_statistic_field (LIKE office_base INCLUDING ALL, name text NOT NULL, answers text NOT NULL, practice text);

-- A conflict search, what it found, and what was decided.
CREATE TABLE office_conflict (LIKE office_base INCLUDING ALL, matter uuid, names text[] NOT NULL, found jsonb NOT NULL, decision text NOT NULL DEFAULT 'undecided',
    decision_reason text, decided_by uuid, decided_at timestamptz);

-- Every copy of a document's bytes. Bytes are kept outside the database.
CREATE TABLE office_document_version (
    office_id   uuid        NOT NULL DEFAULT office_current(),
    document    uuid        NOT NULL,
    version     integer     NOT NULL CHECK (version > 0),
    file_name   text        NOT NULL,
    media_type  text        NOT NULL,
    byte_size   bigint      NOT NULL CHECK (byte_size >= 0),
    sha256      text        NOT NULL,
    storage_ref text        NOT NULL,
    created_by  uuid        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (office_id, document, version),
    FOREIGN KEY (office_id, document) REFERENCES office_document (office_id, record_id)
);

-- The chain of custody of a piece of evidence, only ever added to.
CREATE TABLE office_custody (
    office_id   uuid        NOT NULL DEFAULT office_current(),
    custody_id  bigint      GENERATED ALWAYS AS IDENTITY,
    evidence    uuid        NOT NULL,
    action      text        NOT NULL,
    from_whom   text        NOT NULL,
    to_whom     text        NOT NULL,
    location    text,
    note        text,
    happened_at timestamptz NOT NULL,
    created_by  uuid        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (office_id, custody_id),
    FOREIGN KEY (office_id, evidence) REFERENCES office_evidence (office_id, record_id)
);

-- Notes on a matter, a contact, or a court case the author can open. A
-- private note is its author's alone. A flag asks named people, or
-- everyone who can see it, to look.
CREATE TABLE office_note (
    office_id  uuid        NOT NULL DEFAULT office_current(),
    note_id    uuid        NOT NULL,
    about      text        NOT NULL CHECK (about IN ('matter', 'contact', 'courtCase')),
    row_id     uuid        NOT NULL,
    kind       text        NOT NULL CHECK (kind IN ('note', 'private', 'flag', 'call', 'bookmark')),
    body       text        NOT NULL CHECK (char_length(body) <= 20000 AND (body <> '' OR kind = 'bookmark')),
    flagged_to uuid[]      NOT NULL DEFAULT '{}',
    created_by uuid        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (office_id, note_id),
    CHECK (kind = 'flag' OR flagged_to = '{}')
);
CREATE INDEX office_note_row ON office_note (office_id, about, row_id, created_at);
CREATE UNIQUE INDEX office_bookmark ON office_note (office_id, created_by, about, row_id) WHERE kind = 'bookmark';
CREATE TABLE office_note_seen (
    office_id uuid        NOT NULL DEFAULT office_current(),
    note_id   uuid        NOT NULL,
    user_id   uuid        NOT NULL,
    seen_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (office_id, note_id, user_id),
    FOREIGN KEY (office_id, note_id) REFERENCES office_note ON DELETE CASCADE
);

-- Who did what, with the values a change replaced. Also what makes a
-- repeated request harmless.
CREATE TABLE office_activity (
    office_id   uuid        NOT NULL DEFAULT office_current(),
    activity_id bigint      GENERATED ALWAYS AS IDENTITY,
    user_id     uuid        NOT NULL,
    request_id  text,
    digest      text,
    action      text        NOT NULL,
    kind        text        NOT NULL,
    record_id   uuid,
    matter_id   uuid,
    before      jsonb,
    at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (office_id, activity_id),
    UNIQUE (office_id, user_id, request_id)
);
CREATE INDEX office_activity_matter ON office_activity (office_id, matter_id, activity_id);

-- Only the closed copy of an office that has moved may be deleted.
CREATE FUNCTION office_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND EXISTS (SELECT 1 FROM office o WHERE o.office_id = OLD.office_id AND o.moved_at IS NOT NULL) THEN RETURN OLD; END IF;
    RAISE EXCEPTION '% is only ever added to', TG_TABLE_NAME; END $$;
CREATE TRIGGER append_only BEFORE UPDATE OR DELETE ON office_activity FOR EACH ROW EXECUTE FUNCTION office_append_only();
CREATE TRIGGER append_only BEFORE UPDATE OR DELETE ON office_custody FOR EACH ROW EXECUTE FUNCTION office_append_only();
CREATE TRIGGER append_only BEFORE UPDATE OR DELETE ON office_document_version FOR EACH ROW EXECUTE FUNCTION office_append_only();

DROP TABLE office_file;
DROP TABLE office_base;

-- office_sees: a screened member never sees a matter; a restricted one is
-- seen by its team and the office's administrators.
CREATE FUNCTION office_sees(p_matter uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM office_matter m WHERE m.record_id = p_matter AND m.removed_at IS NULL
        AND NOT EXISTS (SELECT 1 FROM office_screen s WHERE s.matter_id = m.record_id AND s.member = office_user() AND s.removed_at IS NULL)
        AND (NOT m.restricted
            OR EXISTS (SELECT 1 FROM office_assignment a WHERE a.matter_id = m.record_id AND a.member = office_user() AND a.removed_at IS NULL AND a.to_on IS NULL)
            OR EXISTS (SELECT 1 FROM office_member o WHERE o.user_id = office_user() AND o.role = 'admin' AND o.active AND o.removed_at IS NULL)))
$$;

DO $$ DECLARE t text; BEGIN
    FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = current_schema() AND (tablename = 'office' OR tablename LIKE 'office\_%') LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY own_office ON %I USING (office_id = office_current()) WITH CHECK (office_id = office_current())', t);
    END LOOP;
END $$;

-- Before an office is chosen, a person sees only their own memberships and
-- the names of those offices.
CREATE POLICY own_membership ON office_member FOR SELECT USING (office_current() IS NULL AND user_id = office_user());
CREATE POLICY own_offices ON office FOR SELECT USING (office_current() IS NULL AND EXISTS (
    SELECT 1 FROM office_member m WHERE m.office_id = office.office_id AND m.user_id = office_user() AND m.active AND m.removed_at IS NULL));

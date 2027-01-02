-- The judges' bench (ADR 0065): each judge's own notes, marks on documents,
-- folders, work, matters under advisement, order drafts, and sharing. They
-- are the judge's working papers, not the court record, and not the court
-- staff's annotations either: they live in a database of their own, from
-- this same migration set. Every other annotation database has these tables
-- empty, and its role has no rights to them.
--
-- Row security is forced, for the owner too. A transaction names whose
-- bench it opens (judge.id) and who is asking (judge.user). The judge sees
-- everything on their own bench. Anyone else sees only rows that are not
-- private, and only while the judge's grant to them lasts. With no judge
-- named there are no rows.

CREATE FUNCTION judge_current() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('judge.id', true), '')::uuid $$;
CREATE FUNCTION judge_user() RETURNS uuid LANGUAGE sql STABLE AS
$$ SELECT NULLIF(current_setting('judge.user', true), '')::uuid $$;
CREATE FUNCTION judge_today() RETURNS date LANGUAGE sql STABLE AS
$$ SELECT COALESCE(NULLIF(current_setting('judge.today', true), '')::date, current_date) $$;
CREATE FUNCTION judge_owns() RETURNS boolean LANGUAGE sql STABLE AS
$$ SELECT COALESCE(judge_current() = judge_user(), false) $$;

CREATE TABLE judge_base (
    record_id  uuid        PRIMARY KEY,
    judge_id   uuid        NOT NULL DEFAULT judge_current(),
    private    boolean     NOT NULL DEFAULT true,
    created_by uuid        NOT NULL DEFAULT judge_user(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid        NOT NULL DEFAULT judge_user(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    revision   integer     NOT NULL DEFAULT 1,
    request_id text        NOT NULL CHECK (request_id <> '' AND char_length(request_id) <= 100),
    UNIQUE (judge_id, record_id),
    UNIQUE (judge_id, created_by, request_id)
);

-- Whom the judge lets in, and whether they may add and change. A grant to
-- another judge who covers a calendar can end by itself.
CREATE TABLE judge_grant (LIKE judge_base INCLUDING ALL,
    user_id uuid NOT NULL, may_change boolean NOT NULL DEFAULT false, until_on date,
    UNIQUE (judge_id, user_id), CHECK (user_id <> judge_id));

CREATE FUNCTION judge_shares(change boolean) RETURNS boolean LANGUAGE sql STABLE AS
$$ SELECT EXISTS (SELECT 1 FROM judge_grant g WHERE g.judge_id = judge_current() AND g.user_id = judge_user()
    AND (g.until_on IS NULL OR g.until_on >= judge_today()) AND (g.may_change OR NOT change)) $$;

-- A case is named by its ID as the workspace shows it, a document by its
-- API path. Neither is a copy of the record.
CREATE TABLE judge_paper (LIKE judge_base INCLUDING ALL,
    case_id text NOT NULL CHECK (case_id ~ '^[A-Za-z0-9_.-]{1,80}$'));

-- A note on a case, a hearing, or a page of a document; a bookmark; or a
-- highlight. The region is in fractions of the page as shown.
CREATE TABLE judge_note (LIKE judge_paper INCLUDING ALL,
    kind text NOT NULL CHECK (kind IN ('note', 'bookmark', 'highlight')),
    hearing_id text, document text, document_title text, page integer CHECK (page >= 1),
    x real, y real, w real, h real, color text, body text NOT NULL DEFAULT '' CHECK (char_length(body) <= 8000),
    CHECK (kind = 'note' OR document IS NOT NULL), CHECK (kind <> 'note' OR body <> ''),
    CHECK (kind <> 'highlight' OR (x BETWEEN 0 AND 1 AND y BETWEEN 0 AND 1 AND w > 0 AND h > 0 AND x + w <= 1.001 AND y + h <= 1.001)));
CREATE INDEX judge_note_case ON judge_note (judge_id, case_id);

CREATE TABLE judge_folder (LIKE judge_base INCLUDING ALL, name text NOT NULL CHECK (name <> ''), place integer NOT NULL DEFAULT 0);
CREATE TABLE judge_folder_item (LIKE judge_paper INCLUDING ALL, folder_id uuid NOT NULL, document text, document_title text,
    FOREIGN KEY (judge_id, folder_id) REFERENCES judge_folder (judge_id, record_id) ON DELETE CASCADE);
CREATE UNIQUE INDEX judge_folder_once ON judge_folder_item (folder_id, case_id, COALESCE(document, ''));

CREATE TABLE judge_work (LIKE judge_base INCLUDING ALL,
    case_id text CHECK (case_id ~ '^[A-Za-z0-9_.-]{1,80}$'), document text, document_title text, title text NOT NULL CHECK (title <> ''),
    kind text NOT NULL, priority text NOT NULL DEFAULT 'normal', status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done')),
    due_on date, paused_until date, assigned_to uuid, detail text, done_on date, CHECK ((status = 'done') = (done_on IS NOT NULL)));

-- A matter awaiting decision. It is submitted when the last hearing or
-- argument ends, even if briefs are still due.
CREATE TABLE judge_advisement (LIKE judge_paper INCLUDING ALL, matter text NOT NULL CHECK (matter <> ''), taken_on date NOT NULL,
    days integer NOT NULL DEFAULT 60 CHECK (days BETWEEN 1 AND 365), waiting_for text, reason text, expected_on date, decided_on date, decision text,
    CHECK (decided_on >= taken_on));

-- Cases to watch: the last docket entry the judge has seen.
CREATE TABLE judge_watch (LIKE judge_paper INCLUDING ALL, seen_entry integer NOT NULL DEFAULT 0, UNIQUE (judge_id, case_id));

CREATE TABLE judge_phrase (LIKE judge_base INCLUDING ALL, name text NOT NULL CHECK (name <> ''), category text, body text NOT NULL CHECK (body <> '' AND char_length(body) <= 8000));
CREATE TABLE judge_link (LIKE judge_base INCLUDING ALL, name text NOT NULL CHECK (name <> ''), url text NOT NULL CHECK (url ~ '^https://[^\s]+$'));
-- Names that may mean the judge must step aside. Nobody else ever sees them.
CREATE TABLE judge_recusal (LIKE judge_base INCLUDING ALL, name text NOT NULL CHECK (char_length(name) >= 3), reason text, CHECK (private));

-- The judge's own time: chambers days, trial blocks, a session's capacity.
CREATE TABLE judge_block (LIKE judge_base INCLUDING ALL, title text NOT NULL CHECK (title <> ''), kind text NOT NULL, starts_on date NOT NULL,
    start_time time NOT NULL, end_time time NOT NULL, repeats text NOT NULL DEFAULT 'none' CHECK (repeats IN ('none', 'weekly', 'biweekly')),
    until_on date, capacity integer CHECK (capacity >= 0), note text, CHECK (end_time > start_time), CHECK (until_on >= starts_on));

-- One line of a day's calendar: who is here, what is done, a short note.
CREATE TABLE judge_mark (LIKE judge_paper INCLUDING ALL, hearing_id text NOT NULL, checked_in boolean NOT NULL DEFAULT false,
    heard boolean NOT NULL DEFAULT false, short_note text NOT NULL DEFAULT '' CHECK (char_length(short_note) <= 200), UNIQUE (judge_id, hearing_id));

-- An order prepared for the judge's signature: the answers of the court's
-- order form. Signing is a court transaction and goes through order.sign.
CREATE TABLE judge_draft (LIKE judge_paper INCLUDING ALL, packet text NOT NULL, title text NOT NULL, forms jsonb NOT NULL, stamp text, lang text,
    status text NOT NULL DEFAULT 'preparing' CHECK (status IN ('preparing', 'ready', 'returned', 'signed')), reason text, command_id text,
    CHECK (status <> 'returned' OR reason <> ''), CHECK (status <> 'signed' OR command_id <> ''));

-- How a person likes to see a bench.
CREATE TABLE judge_pref (judge_id uuid NOT NULL DEFAULT judge_current(), user_id uuid NOT NULL DEFAULT judge_user(), body jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (judge_id, user_id));

DO $$ DECLARE t text; BEGIN
  FOREACH t IN ARRAY ARRAY['note', 'folder', 'folder_item', 'work', 'advisement', 'watch', 'phrase', 'link', 'recusal', 'block', 'mark', 'draft'] LOOP
    EXECUTE format('ALTER TABLE judge_%I ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY own ON judge_%I USING (judge_id = judge_current() AND judge_owns())', t);
    EXECUTE format('CREATE POLICY shared_read ON judge_%I FOR SELECT USING (judge_id = judge_current() AND NOT private AND judge_shares(false))', t);
    EXECUTE format('CREATE POLICY shared_add ON judge_%I FOR INSERT WITH CHECK (judge_id = judge_current() AND NOT private AND created_by = judge_user() AND judge_shares(true))', t);
    EXECUTE format('CREATE POLICY shared_change ON judge_%I FOR UPDATE USING (judge_id = judge_current() AND NOT private AND judge_shares(true)) WITH CHECK (judge_id = judge_current() AND NOT private)', t);
    EXECUTE format('CREATE POLICY shared_remove ON judge_%I FOR DELETE USING (judge_id = judge_current() AND NOT private AND created_by = judge_user() AND judge_shares(true))', t);
  END LOOP;
END $$;
-- A case in a private folder is as private as the folder.
CREATE POLICY in_folder ON judge_folder_item AS RESTRICTIVE USING (EXISTS (SELECT 1 FROM judge_folder f WHERE f.record_id = folder_id));

ALTER TABLE judge_grant ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY own ON judge_grant USING (judge_id = judge_current() AND judge_owns());
CREATE POLICY mine ON judge_grant FOR SELECT USING (user_id = judge_user()); -- whose benches a person may open
ALTER TABLE judge_pref ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY mine ON judge_pref USING (judge_id = judge_current() AND user_id = judge_user() AND (judge_owns() OR judge_shares(false)));
CREATE POLICY own ON judge_pref FOR DELETE USING (judge_id = judge_current() AND judge_owns());
-- Not used for rows; only to make the others.
ALTER TABLE judge_base ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE judge_paper ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

-- judge_erase deletes a judge's whole bench, for the judge alone: when they
-- leave, or on request. It returns how many records there were.
CREATE FUNCTION judge_erase() RETURNS bigint LANGUAGE plpgsql AS $$
DECLARE t text; n bigint; total bigint := 0; BEGIN
  IF NOT judge_owns() THEN RAISE EXCEPTION 'only the judge may erase a bench' USING ERRCODE = '42501'; END IF;
  FOREACH t IN ARRAY ARRAY['folder_item', 'folder', 'note', 'work', 'advisement', 'watch', 'phrase', 'link', 'recusal', 'block', 'mark', 'draft', 'grant', 'pref'] LOOP
    EXECUTE format('DELETE FROM judge_%s WHERE judge_id = judge_current()', t);
    GET DIAGNOSTICS n = ROW_COUNT; total := total + n;
  END LOOP;
  RETURN total;
END $$;

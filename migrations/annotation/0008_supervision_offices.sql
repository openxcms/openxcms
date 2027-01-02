-- Supervision offices (ADR 0060): the working files of probation, parole,
-- pretrial services, diversion, and specialty court agencies. They are
-- offices like the attorneys' (0007): the same people, matters, team,
-- documents, notes, activity, and row security. An agency's matter is one
-- supervised person's case. These are the records only such an agency keeps.

ALTER TABLE office ADD COLUMN kind text NOT NULL DEFAULT 'law' CHECK (kind IN ('law', 'supervision')),
    ADD COLUMN next_receipt integer NOT NULL DEFAULT 1;

ALTER TABLE office_matter ALTER COLUMN side SET DEFAULT 'agency',
    ADD COLUMN client uuid, ADD COLUMN level text, ADD COLUMN test_group text, ADD COLUMN safety text,
    ADD FOREIGN KEY (office_id, client) REFERENCES office_contact (office_id, record_id);
ALTER TABLE office_event ADD COLUMN shared boolean NOT NULL DEFAULT false; -- shown to the supervised person

CREATE TABLE office_base (LIKE office_template INCLUDING ALL);
ALTER TABLE office_base DROP COLUMN name, DROP COLUMN kind, DROP COLUMN practice, DROP COLUMN body;
CREATE TABLE office_file (LIKE office_base INCLUDING ALL, matter_id uuid NOT NULL);

-- What a person is supervised under, and until when. ends_on is computed
-- from the start, the period, and the adjustments; it is empty while the
-- time is not running.
CREATE TABLE office_term (LIKE office_file INCLUDING ALL, program text NOT NULL, authority text NOT NULL, court_number text, judge text, offenses text, ordered_on date,
    starts_on date NOT NULL, period integer CHECK (period > 0), period_unit text, governing boolean NOT NULL DEFAULT false, status text NOT NULL, ended_on date,
    tolled_days integer NOT NULL DEFAULT 0, credit_days integer NOT NULL DEFAULT 0, ends_on date);
CREATE TABLE office_adjustment (LIKE office_file INCLUDING ALL, term uuid NOT NULL, kind text NOT NULL, from_on date NOT NULL, to_on date, days integer CHECK (days > 0),
    basis text NOT NULL, CHECK (to_on >= from_on));
CREATE TABLE office_requirement (LIKE office_file INCLUDING ALL, requirement text NOT NULL, kind text NOT NULL, term uuid, special boolean NOT NULL DEFAULT false,
    hours numeric(6,2) CHECK (hours > 0), starts_on date, due_on date, status text NOT NULL, note text);
CREATE TABLE office_assessment (LIKE office_file INCLUDING ALL, instrument uuid NOT NULL, purpose text NOT NULL, assessed_on date NOT NULL, answers jsonb NOT NULL, score integer NOT NULL,
    level text NOT NULL, needs text, next_on date, override_level text, override_reason text, approval text NOT NULL DEFAULT 'none', approved_by uuid, approved_at timestamptz);
CREATE TABLE office_goal (LIKE office_file INCLUDING ALL, need text NOT NULL, goal text NOT NULL, steps text, strengths text, readiness text, target_on date, status text NOT NULL);
CREATE TABLE office_visit (LIKE office_file INCLUDING ALL, kind text NOT NULL, result text NOT NULL, happened_at timestamptz NOT NULL, member uuid, contact uuid,
    minutes integer CHECK (minutes BETWEEN 1 AND 1440), location text, need text, note text, check_in jsonb);
CREATE TABLE office_drug_test (LIKE office_file INCLUDING ALL, collected_on date NOT NULL, kind text NOT NULL, reason text NOT NULL, result text NOT NULL, substances text,
    confirmation text NOT NULL, lab text, observed_by text, note text);
-- A person's consent that a treatment provider's information goes to a
-- recipient (42 CFR part 2).
CREATE TABLE office_consent (LIKE office_file INCLUDING ALL, provider uuid NOT NULL, recipient text NOT NULL, purpose text NOT NULL, information text NOT NULL,
    signed_on date NOT NULL, expires_on date NOT NULL, revoked_on date, CHECK (expires_on >= signed_on));
CREATE TABLE office_referral (LIKE office_file INCLUDING ALL, service text NOT NULL, provider uuid NOT NULL, requirement uuid, referred_on date NOT NULL, started_on date, ended_on date,
    attended integer NOT NULL DEFAULT 0, missed integer NOT NULL DEFAULT 0, status text NOT NULL, note text);
CREATE TABLE office_service_hours (LIKE office_file INCLUDING ALL, requirement uuid NOT NULL, worked_on date NOT NULL, site text NOT NULL, hours numeric(6,2) NOT NULL CHECK (hours > 0 AND hours <= 24), verified_by text);
CREATE TABLE office_violation (LIKE office_file INCLUDING ALL, kind text NOT NULL, requirement uuid, occurred_on date NOT NULL, description text NOT NULL, severity text NOT NULL,
    status text NOT NULL, disposition text NOT NULL, reported_on date);
CREATE TABLE office_response (LIKE office_file INCLUDING ALL, kind text NOT NULL, behavior text NOT NULL, action text NOT NULL, violation uuid, given_on date NOT NULL,
    given_by text NOT NULL, jail_days integer NOT NULL DEFAULT 0 CHECK (jail_days >= 0), note text);
CREATE TABLE office_phase (LIKE office_file INCLUDING ALL, phase uuid NOT NULL, started_on date NOT NULL, ended_on date, override_reason text);
CREATE UNIQUE INDEX office_phase_now ON office_phase (office_id, matter_id) WHERE ended_on IS NULL AND removed_at IS NULL;
CREATE TABLE office_staffing (LIKE office_file INCLUDING ALL, held_on date NOT NULL, attended boolean NOT NULL DEFAULT false, progress text, recommendation text, decision text, next_on date);
CREATE TABLE office_monitor (LIKE office_file INCLUDING ALL, kind text NOT NULL, device_number text, vendor text, schedule text, installed_on date, removed_on date, status text NOT NULL,
    CHECK (removed_on >= installed_on));
CREATE TABLE office_alert (LIKE office_file INCLUDING ALL, monitor uuid NOT NULL, happened_at timestamptz NOT NULL, kind text NOT NULL, resolution text NOT NULL, note text);
-- What the person owes, as the agency follows it. The court's ledger is the
-- official account.
CREATE TABLE office_obligation (LIKE office_file INCLUDING ALL, kind text NOT NULL, description text NOT NULL, payee uuid, amount bigint NOT NULL CHECK (amount > 0),
    installment bigint CHECK (installment > 0), currency text NOT NULL DEFAULT 'USD', due_on date, waived bigint NOT NULL DEFAULT 0, waived_reason text, paid bigint NOT NULL DEFAULT 0,
    CHECK (waived >= 0 AND paid >= 0 AND paid + waived <= amount));
CREATE TABLE office_payment (LIKE office_file INCLUDING ALL, obligation uuid NOT NULL, paid_on date NOT NULL, amount bigint NOT NULL CHECK (amount > 0), currency text NOT NULL DEFAULT 'USD',
    method text NOT NULL, receipt integer NOT NULL, voided_on date, void_reason text, UNIQUE (office_id, receipt));
CREATE TABLE office_investigation (LIKE office_file INCLUDING ALL, kind text NOT NULL, requested_by text, requested_on date NOT NULL, due_on date, assignee uuid, status text NOT NULL,
    recommendation text, recommendation_text text, submitted_on date, decision text, decided_on date);
CREATE TABLE office_transfer (LIKE office_file INCLUDING ALL, direction text NOT NULL, kind text NOT NULL, jurisdiction text NOT NULL, requested_on date NOT NULL, reply_due date,
    status text NOT NULL, replied_on date, reason text);
CREATE TABLE office_warrant (LIKE office_file INCLUDING ALL, kind text NOT NULL, number text, requested_on date NOT NULL, issued_on date, reason text NOT NULL, status text NOT NULL, cleared_on date);
CREATE TABLE office_place (LIKE office_file INCLUDING ALL, kind text NOT NULL, name text, address text, from_on date NOT NULL, to_on date, verified_on date, verified_by text, note text,
    CHECK (to_on >= from_on));
-- The supervised person's own account, to see their conditions and check in.
CREATE TABLE office_client_access (LIKE office_file INCLUDING ALL, user_id uuid NOT NULL, active boolean NOT NULL DEFAULT true);
CREATE UNIQUE INDEX office_client_access_once ON office_client_access (office_id, matter_id, user_id) WHERE removed_at IS NULL;

DO $$ DECLARE t text; BEGIN
    FOREACH t IN ARRAY ARRAY['term', 'adjustment', 'requirement', 'assessment', 'goal', 'visit', 'drug_test', 'consent', 'referral', 'service_hours', 'violation', 'response', 'phase', 'staffing',
        'monitor', 'alert', 'obligation', 'payment', 'investigation', 'transfer', 'warrant', 'place', 'client_access'] LOOP
        EXECUTE format('ALTER TABLE %I ADD FOREIGN KEY (office_id, matter_id) REFERENCES office_matter (office_id, record_id)', 'office_' || t);
        EXECUTE format('CREATE INDEX ON %I (office_id, matter_id)', 'office_' || t);
    END LOOP;
END $$;

-- What an agency sets up for itself.
CREATE TABLE office_instrument (LIKE office_base INCLUDING ALL, name text NOT NULL, version text, questions text NOT NULL, levels text NOT NULL,
    reassess_after integer CHECK (reassess_after > 0), active boolean NOT NULL DEFAULT true);
CREATE TABLE office_standard (LIKE office_base INCLUDING ALL, level text NOT NULL, practice text, kind text NOT NULL, count integer NOT NULL CHECK (count BETWEEN 1 AND 100),
    period integer NOT NULL CHECK (period BETWEEN 1 AND 1100));
CREATE TABLE office_guide (LIKE office_base INCLUDING ALL, kind text NOT NULL, severity text, level text, action text NOT NULL);
CREATE TABLE office_phase_rule (LIKE office_base INCLUDING ALL, name text NOT NULL, practice text, position integer NOT NULL CHECK (position > 0), minimum_days integer NOT NULL DEFAULT 0,
    sober_days integer NOT NULL DEFAULT 0, criteria text);

DROP TABLE office_file;
DROP TABLE office_base;

DO $$ DECLARE t text; BEGIN
    FOR t IN SELECT c.relname FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace AND c.relkind = 'r' AND c.relname LIKE 'office\_%' AND NOT c.relrowsecurity LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY own_office ON %I USING (office_id = office_current()) WITH CHECK (office_id = office_current())', t);
    END LOOP;
END $$;

-- Before an office is named, a supervised person sees only which agencies
-- gave them access.
CREATE POLICY own_access ON office_client_access FOR SELECT USING (office_current() IS NULL AND user_id = office_user());
CREATE POLICY own_agencies ON office FOR SELECT USING (office_current() IS NULL AND EXISTS (
    SELECT 1 FROM office_client_access a WHERE a.office_id = office.office_id AND a.user_id = office_user() AND a.active AND a.removed_at IS NULL));

-- When each contact standard next needs a contact, for every open case not
-- in custody: a period after the last contact that still counts toward the
-- number the standard asks for, or after the case opened.
-- office.zone is the court's time zone, set for each transaction.
CREATE FUNCTION office_contacts_due() RETURNS TABLE (matter_id uuid, kind text, count integer, period integer, last_on date, due_on date) LANGUAGE sql STABLE AS $$
    SELECT m.record_id, s.kind, s.count, s.period, l.last_on, COALESCE(n.at_on, m.opened_on) + s.period
    FROM office_matter m
    JOIN office_standard s ON s.level = m.level AND (s.practice IS NULL OR s.practice = m.practice) AND s.removed_at IS NULL
    CROSS JOIN LATERAL (SELECT COALESCE(NULLIF(current_setting('office.zone', true), ''), 'UTC') AS name) z
    LEFT JOIN LATERAL (SELECT max((v.happened_at AT TIME ZONE z.name)::date) AS last_on FROM office_visit v
        WHERE v.matter_id = m.record_id AND v.kind = s.kind AND v.result = 'completed' AND v.removed_at IS NULL) l ON true
    LEFT JOIN LATERAL (SELECT (v.happened_at AT TIME ZONE z.name)::date AS at_on FROM office_visit v
        WHERE v.matter_id = m.record_id AND v.kind = s.kind AND v.result = 'completed' AND v.removed_at IS NULL ORDER BY v.happened_at DESC OFFSET s.count - 1 LIMIT 1) n ON true
    WHERE m.status = 'open' AND NOT m.in_custody AND m.removed_at IS NULL $$;

-- The day a person's sobriety counts from: their last test that was
-- positive, admitted, refused, or missed, or the day the case opened.
CREATE FUNCTION office_sober_since(p_matter uuid) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT GREATEST(m.opened_on, (SELECT max(t.collected_on) FROM office_drug_test t WHERE t.matter_id = m.record_id AND t.removed_at IS NULL
        AND (t.result IN ('admitted', 'refused', 'missed') OR (t.result = 'positive' AND t.confirmation <> 'notConfirmed'))))
    FROM office_matter m WHERE m.record_id = p_matter $$;

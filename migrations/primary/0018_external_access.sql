-- External readers and enrollment (roadmap step 6, ADR 0030): accounts are
-- staff or external; an attorney's appearance in a case is what lets them
-- read it; the external reader service reads the record only through the
-- external_* functions below, whose database role may do nothing else.

-- Staff use the workspace; external accounts (attorneys and other approved
-- readers) use the external reader service, read-only. Each service
-- refuses the other kind's sign-in.
ALTER TABLE app_user
    ADD COLUMN kind text NOT NULL DEFAULT 'staff' CHECK (kind IN ('staff', 'external'));

-- An attorney's appearance for a participant in a case, entered and
-- withdrawn as court events. Only an active appearance (withdrawn_event_id
-- IS NULL) lets the attorney read the case.
CREATE TABLE appearance (
    appearance_id      uuid        PRIMARY KEY,
    case_id            uuid        NOT NULL REFERENCES court_case,
    user_id            uuid        NOT NULL REFERENCES app_user,
    participant_key    text        NOT NULL,   -- whom they represent, by the case's name for them
    from_at            timestamptz NOT NULL,
    until_at           timestamptz,
    entered_event_id   bigint      NOT NULL REFERENCES case_event,
    withdrawn_event_id bigint      REFERENCES case_event,
    command_id         uuid        NOT NULL,
    CHECK ((until_at IS NULL) = (withdrawn_event_id IS NULL))
);

CREATE UNIQUE INDEX appearance_active ON appearance (case_id, user_id) WHERE withdrawn_event_id IS NULL;
CREATE INDEX appearance_user ON appearance (user_id) WHERE withdrawn_event_id IS NULL;

-- appears: the viewer has an active appearance in the case.
CREATE FUNCTION appears(p_case uuid, p_viewer text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM appearance WHERE case_id = p_case AND user_id::text = p_viewer AND withdrawn_event_id IS NULL)
$$;

-- case_disclosure (ADR 0028), now with counsel: an attorney with an active
-- appearance is one of the case's participants, beside its filer. They read
-- an open case, a confidential one with each detail read audited, and a
-- sealed one whose seal includes participants. An expungement still hides
-- the case from everyone.
CREATE OR REPLACE FUNCTION case_disclosure(p_case uuid, p_viewer text, p_restricted boolean, p_staff boolean) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH c AS (
        SELECT f.submitted_by::text AS filer, COALESCE(f.confidential, false) AS confidential
        FROM court_case c LEFT JOIN filing f ON f.filing_id = c.filing_id WHERE c.case_id = p_case),
    r AS (
        SELECT kind, audience, participants FROM disclosure_restriction
        WHERE case_id = p_case AND target = 'case' AND kind IN ('seal', 'expunge') AND ended_event_id IS NULL),
    g AS (
        SELECT 1 FROM access_grant WHERE case_id = p_case AND user_id::text = p_viewer AND effective @> now()),
    p AS (
        SELECT (SELECT filer FROM c) IS NOT DISTINCT FROM p_viewer OR appears(p_case, p_viewer) AS participant)
    SELECT CASE
        WHEN NOT EXISTS (SELECT 1 FROM c) OR p_viewer IS NULL OR p_viewer = '' THEN 'hidden'
        WHEN EXISTS (SELECT 1 FROM r WHERE kind = 'expunge') THEN 'hidden'
        WHEN EXISTS (SELECT 1 FROM r WHERE kind = 'seal') THEN
            CASE WHEN EXISTS (SELECT 1 FROM g)
                   OR NOT EXISTS (SELECT 1 FROM r WHERE kind = 'seal'
                        AND NOT (p_staff AND audience && viewer_roles(p_viewer))
                        AND NOT (participants AND (SELECT participant FROM p)))
                 THEN 'sealed' ELSE 'hidden' END
        WHEN (SELECT filer FROM c) IS NOT DISTINCT FROM p_viewer THEN 'open'
        WHEN appears(p_case, p_viewer) THEN
            CASE WHEN (SELECT confidential FROM c) THEN 'confidential' ELSE 'open' END
        WHEN NOT p_staff THEN 'hidden'
        WHEN (SELECT confidential FROM c) THEN
            CASE WHEN p_restricted OR EXISTS (SELECT 1 FROM g) THEN 'confidential' ELSE 'hidden' END
        ELSE 'open'
    END
$$;

-- ---------------------------------------------------------------- external reads
-- The external reader service's role may execute these and read nothing
-- else (scripts/dev-db.sh grants). Each takes the reader's user ID, applies
-- case_disclosure as an external viewer (no workspace roles), and returns
-- only the fields the court lets counsel see. They run as their owner, with
-- the search path they were created with.

-- external_account: the active external account linked to a sign-in.
CREATE FUNCTION external_account(p_issuer text, p_subject text) RETURNS uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT user_id FROM app_user WHERE oidc_issuer = p_issuer AND oidc_subject = p_subject AND status = 'active' AND kind = 'external'
$$;

CREATE FUNCTION external_account_active(p_user uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT EXISTS (SELECT 1 FROM app_user WHERE user_id = p_user AND status = 'active' AND kind = 'external')
$$;

-- external_session_ok: a session's account is still an active external
-- account, linked to the sign-in the session began with.
CREATE FUNCTION external_session_ok(p_user uuid, p_issuer text, p_subject text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT EXISTS (SELECT 1 FROM app_user WHERE user_id = p_user AND status = 'active' AND kind = 'external'
                   AND oidc_issuer = p_issuer AND oidc_subject = p_subject)
$$;

CREATE FUNCTION external_user(p_user uuid) RETURNS TABLE (display_name text, initials text, role_title text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT display_name, initials, role_title FROM app_user WHERE user_id = p_user AND status = 'active' AND kind = 'external'
$$;

-- external_disclosure: the reader's level for a case; hidden unless they
-- are an active external account.
CREATE FUNCTION external_disclosure(p_user uuid, p_case uuid) RETURNS text
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT CASE WHEN external_account_active(p_user) THEN case_disclosure(p_case, p_user::text, false, false) ELSE 'hidden' END
$$;

-- external_cases: the cases the reader appears in and may see. A sealed
-- case is listed as "Sealed case"; its caption needs an audited read.
CREATE FUNCTION external_cases(p_user uuid)
RETURNS TABLE (case_id uuid, case_number text, caption text, state text, opened_at timestamptz, disclosure text, represents text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT c.case_id, COALESCE(n.number, ''),
           CASE WHEN d.level = 'sealed' THEN 'Sealed case' ELSE COALESCE(cap.caption, '') END,
           c.state, c.opened_at, d.level, a.participant_key
    FROM appearance a
    JOIN court_case c USING (case_id)
    CROSS JOIN LATERAL (SELECT external_disclosure(p_user, c.case_id) AS level) d
    LEFT JOIN case_number n ON n.case_id = c.case_id
    LEFT JOIN case_caption_current cap ON cap.case_id = c.case_id AND upper_inf(cap.valid_during)
    WHERE a.user_id = p_user AND a.withdrawn_event_id IS NULL AND d.level <> 'hidden'
    ORDER BY c.opened_at DESC
$$;

-- external_case: one case's heading, if the reader may see it.
CREATE FUNCTION external_case(p_user uuid, p_case uuid)
RETURNS TABLE (case_id uuid, case_number text, caption text, state text, opened_at timestamptz, disclosure text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT c.case_id, COALESCE(n.number, ''), COALESCE(cap.caption, ''), c.state, c.opened_at, d.level
    FROM court_case c
    CROSS JOIN LATERAL (SELECT external_disclosure(p_user, c.case_id) AS level) d
    LEFT JOIN case_number n ON n.case_id = c.case_id
    LEFT JOIN case_caption_current cap ON cap.case_id = c.case_id AND upper_inf(cap.valid_during)
    WHERE c.case_id = p_case AND d.level <> 'hidden'
$$;

CREATE FUNCTION external_parties(p_user uuid, p_case uuid)
RETURNS TABLE (participant_key text, role text, name text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT p.participant_key, p.role, COALESCE(pn.full_name, '')
    FROM case_participation p
    LEFT JOIN party_name_current pn ON pn.party_id = p.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
    WHERE p.case_id = p_case AND p.until_at IS NULL AND external_disclosure(p_user, p_case) <> 'hidden'
    ORDER BY p.role, p.participant_key
$$;

-- A document is withheld from counsel when any filing holds it as a
-- confidential document.
CREATE FUNCTION external_document_open(p_doc uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT NOT EXISTS (SELECT 1 FROM filing_document WHERE document_version_id = p_doc AND confidential)
$$;

CREATE FUNCTION external_docket(p_user uuid, p_case uuid)
RETURNS TABLE (entry_number integer, text text, entered_at timestamptz, filed_on date, documents jsonb)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT e.entry_number, e.text, e.entered_at, e.filed_on,
           COALESCE((SELECT jsonb_agg(jsonb_build_object('documentId', v.document_version_id, 'fileName', v.file_name,
                        'mediaType', v.media_type, 'size', v.byte_size) ORDER BY v.file_name)
                     FROM docket_entry_document dd JOIN document_version v USING (document_version_id)
                     WHERE dd.case_id = e.case_id AND dd.entry_number = e.entry_number AND external_document_open(v.document_version_id)), '[]')
    FROM docket_entry e
    WHERE e.case_id = p_case AND external_disclosure(p_user, p_case) <> 'hidden'
    ORDER BY e.entry_number
$$;

CREATE FUNCTION external_hearings(p_user uuid, p_case uuid)
RETURNS TABLE (hearing_id uuid, starts_at timestamptz, location text, purpose text, outcome text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT h.hearing_id, cs.starts_at, cs.location, h.purpose, COALESCE(o.outcome, '')
    FROM hearing h JOIN calendar_session cs USING (session_id) LEFT JOIN hearing_outcome o USING (hearing_id)
    WHERE h.case_id = p_case AND external_disclosure(p_user, p_case) <> 'hidden'
    ORDER BY cs.starts_at
$$;

-- external_document: a docket document's stored bytes reference, if the
-- reader may download it.
CREATE FUNCTION external_document(p_user uuid, p_case uuid, p_doc uuid)
RETURNS TABLE (storage_ref text, media_type text, file_name text, byte_size bigint, sha256 bytea)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path FROM CURRENT AS $$
    SELECT v.storage_ref, v.media_type, v.file_name, v.byte_size, v.sha256
    FROM docket_entry_document dd JOIN document_version v USING (document_version_id)
    WHERE dd.case_id = p_case AND v.document_version_id = p_doc AND external_document_open(p_doc)
      AND external_disclosure(p_user, p_case) <> 'hidden'
    LIMIT 1
$$;

-- Functions are executable by everyone unless revoked. Only the external
-- reader service's role may call these (granted per deployment).
DO $$ DECLARE f regprocedure; BEGIN
    FOR f IN SELECT p.oid::regprocedure FROM pg_proc p
             WHERE p.pronamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema()) AND p.proname LIKE 'external\_%' LOOP
        EXECUTE format('REVOKE EXECUTE ON FUNCTION %s FROM PUBLIC', f);
    END LOOP;
END $$;

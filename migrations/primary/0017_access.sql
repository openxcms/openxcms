-- Access to the court record (roadmap step 5, ADR 0028): sealing and
-- expungement of whole cases, break-glass grants, one rule for what each
-- viewer may see, and the public projection the portal reads.

-- A restriction's kind. The engine's restrictDisclosure results stay
-- 'confidential' (a target within the case, such as a care plan); a seal
-- or an expungement has target 'case'. A whole-case restriction is in
-- force until an event ends it: an unsealing sets ended_event_id and closes
-- the effective range (the court's dates; reads go by ended_event_id).
ALTER TABLE disclosure_restriction
    ADD COLUMN kind           text    NOT NULL DEFAULT 'confidential' CHECK (kind IN ('confidential', 'seal', 'expunge')),
    ADD COLUMN participants   boolean NOT NULL DEFAULT false,  -- the audience includes the case's participants (on the write path, its filer)
    ADD COLUMN ended_event_id bigint  REFERENCES case_event,
    ADD CONSTRAINT whole_case_kinds CHECK (kind = 'confidential' OR target = 'case');

CREATE INDEX disclosure_restriction_case ON disclosure_restriction (case_id) WHERE target = 'case';

-- Break-glass: a user outside a restricted case's audience reads it for a
-- stated reason, for a limited time, measured by the database's clock. The
-- row is also the record a reviewer reads after the fact.
CREATE TABLE access_grant (
    grant_id    uuid        PRIMARY KEY,
    case_id     uuid        NOT NULL REFERENCES court_case,
    user_id     uuid        NOT NULL REFERENCES app_user,
    reason      text        NOT NULL CHECK (char_length(reason) BETWEEN 10 AND 1000),
    effective   tstzrange   NOT NULL CHECK (NOT isempty(effective) AND NOT upper_inf(effective)),
    command_id  uuid        NOT NULL
);

CREATE INDEX access_grant_viewer ON access_grant (user_id, case_id);

-- viewer_roles: the workspace roles a user holds, directly and through groups.
CREATE FUNCTION viewer_roles(p_viewer text) RETURNS text[]
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(array_agg(role), '{}') FROM (
        SELECT role FROM user_role WHERE user_id::text = p_viewer
        UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id::text = p_viewer) r
$$;

-- case_disclosure is the one rule every read path applies to a case
-- (domain rule 3). p_restricted: the viewer holds the role that reads
-- confidential filings; p_staff: the viewer holds any workspace role.
--   hidden        the viewer may not know the case exists
--   open          the viewer may read it
--   confidential  the viewer may read it, and each detail read is audited
--   sealed        as confidential, and lists show it without its caption
-- An expungement hides the case from everyone, break-glass included. A seal
-- admits a viewer only if every active seal does (its audience holds one of
-- the viewer's roles, or it includes participants and the viewer is the
-- case's filer), or the viewer holds an active break-glass grant.
CREATE FUNCTION case_disclosure(p_case uuid, p_viewer text, p_restricted boolean, p_staff boolean) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH c AS (
        SELECT f.submitted_by::text AS filer, COALESCE(f.confidential, false) AS confidential
        FROM court_case c LEFT JOIN filing f ON f.filing_id = c.filing_id WHERE c.case_id = p_case),
    r AS (
        SELECT kind, audience, participants FROM disclosure_restriction
        WHERE case_id = p_case AND target = 'case' AND kind IN ('seal', 'expunge') AND ended_event_id IS NULL),
    g AS (
        SELECT 1 FROM access_grant WHERE case_id = p_case AND user_id::text = p_viewer AND effective @> now())
    SELECT CASE
        WHEN NOT EXISTS (SELECT 1 FROM c) OR p_viewer IS NULL OR p_viewer = '' THEN 'hidden'
        WHEN EXISTS (SELECT 1 FROM r WHERE kind = 'expunge') THEN 'hidden'
        WHEN EXISTS (SELECT 1 FROM r WHERE kind = 'seal') THEN
            CASE WHEN EXISTS (SELECT 1 FROM g)
                   OR NOT EXISTS (SELECT 1 FROM r WHERE kind = 'seal'
                        AND NOT (p_staff AND audience && viewer_roles(p_viewer))
                        AND NOT (participants AND (SELECT filer FROM c) IS NOT DISTINCT FROM p_viewer))
                 THEN 'sealed' ELSE 'hidden' END
        WHEN (SELECT filer FROM c) IS NOT DISTINCT FROM p_viewer THEN 'open'
        WHEN NOT p_staff THEN 'hidden'
        WHEN (SELECT confidential FROM c) THEN
            CASE WHEN p_restricted OR EXISTS (SELECT 1 FROM g) THEN 'confidential' ELSE 'hidden' END
        ELSE 'open'
    END
$$;

-- filing_disclosure applies the same rule to a filing: hidden if a case it
-- opened or was recorded on is hidden from the viewer; sealed if one is
-- sealed; confidential for a confidential filing read by anyone but its filer.
CREATE FUNCTION filing_disclosure(p_filing uuid, p_viewer text, p_restricted boolean, p_staff boolean) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH f AS (
        SELECT submitted_by::text AS filer, confidential FROM filing WHERE filing_id = p_filing),
    cs AS (
        SELECT case_disclosure(c.case_id, p_viewer, p_restricted, p_staff) AS d FROM court_case c WHERE c.filing_id = p_filing
        UNION ALL
        SELECT case_disclosure(fr.case_id, p_viewer, p_restricted, p_staff) FROM filing_recording fr
        WHERE fr.filing_id = p_filing AND fr.result = 'recorded')
    SELECT CASE
        WHEN NOT EXISTS (SELECT 1 FROM f) OR p_viewer IS NULL OR p_viewer = '' THEN 'hidden'
        WHEN EXISTS (SELECT 1 FROM cs WHERE d = 'hidden') THEN 'hidden'
        WHEN NOT ((SELECT filer FROM f) = p_viewer
                  OR (p_staff AND (NOT (SELECT confidential FROM f) OR p_restricted))
                  OR EXISTS (SELECT 1 FROM cs WHERE d IN ('confidential', 'sealed'))) THEN 'hidden'
        WHEN EXISTS (SELECT 1 FROM cs WHERE d = 'sealed') THEN 'sealed'
        WHEN (SELECT confidential FROM f) AND (SELECT filer FROM f) <> p_viewer THEN 'confidential'
        ELSE 'open'
    END
$$;

-- The public projection (ADR 0016): only what the court's publication
-- policy discloses, rewritten by the processor in the transaction of each
-- change to a case. The public API reads these tables and nothing else; in
-- deployments its database role may read only them.
CREATE TABLE public_case (
    case_id     uuid        PRIMARY KEY,
    number      text        NOT NULL,
    caption     text        NOT NULL,
    type        text        NOT NULL,
    status      text        NOT NULL,
    filed       date        NOT NULL,
    county      text        NOT NULL,
    judge       text        NOT NULL,
    words       text        NOT NULL   -- lowercase caption, number, and party names, for prefix search
);

CREATE TABLE public_party (
    case_id     uuid        NOT NULL REFERENCES public_case ON DELETE CASCADE,
    party_id    uuid        NOT NULL,
    name        text        NOT NULL,
    role        text        NOT NULL,
    PRIMARY KEY (case_id, party_id, role)
);

CREATE INDEX public_party_party ON public_party (party_id);

CREATE TABLE public_hearing (
    hearing_id  uuid        PRIMARY KEY,
    case_id     uuid        NOT NULL REFERENCES public_case ON DELETE CASCADE,
    type        text        NOT NULL,
    starts_at   timestamptz NOT NULL,
    time_zone   text        NOT NULL,
    courtroom   text        NOT NULL,
    judge       text        NOT NULL,
    status      text        NOT NULL
);

CREATE TABLE public_docket (
    case_id     uuid        NOT NULL REFERENCES public_case ON DELETE CASCADE,
    number      integer     NOT NULL,
    entered     date        NOT NULL,
    text        text        NOT NULL,
    PRIMARY KEY (case_id, number)
);

-- Which policy the projection was built under; a different policy at
-- start-up rebuilds it.
CREATE TABLE public_projection_state (
    only_row      boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    policy_digest text        NOT NULL,
    built_at      timestamptz NOT NULL
);

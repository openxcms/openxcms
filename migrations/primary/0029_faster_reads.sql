-- Reads at a full court's size (ADR 0066): identifiers compared as
-- identifiers, and the indexes the lists, calendars, and search need.

-- as_id reads an identifier a user sent. Text that is not one is null, which
-- matches no row, so callers need no check of their own. It is PL/pgSQL, not
-- SQL, so the planner never folds the cast before the test.
CREATE FUNCTION as_id(p text) RETURNS uuid
LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE AS $$
BEGIN
    IF pg_input_is_valid(p, 'uuid') THEN
        RETURN p::uuid;
    END IF;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION viewer_roles(p_viewer text) RETURNS text[]
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(array_agg(role), '{}') FROM (
        SELECT role FROM user_role WHERE user_id = as_id(p_viewer)
        UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = as_id(p_viewer)) r
$$;

CREATE OR REPLACE FUNCTION appears(p_case uuid, p_viewer text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM appearance WHERE case_id = p_case AND user_id = as_id(p_viewer) AND withdrawn_event_id IS NULL)
$$;

CREATE INDEX court_case_opened ON court_case (opened_at DESC, case_id);
CREATE INDEX court_case_filing ON court_case (filing_id) WHERE filing_id IS NOT NULL;
CREATE INDEX case_participation_party ON case_participation (party_id);
CREATE INDEX hearing_session ON hearing (session_id);
CREATE INDEX calendar_session_starts ON calendar_session (starts_at);
CREATE INDEX filing_case ON filing (case_id) WHERE case_id IS NOT NULL;

-- Search finds the start of any word in a name, caption, or number.
CREATE EXTENSION IF NOT EXISTS pg_trgm SCHEMA public;
CREATE INDEX party_name_words ON party_name USING gin (lower(full_name) public.gin_trgm_ops);
CREATE INDEX case_caption_words ON case_caption USING gin (lower(caption) public.gin_trgm_ops);
CREATE INDEX case_number_words ON case_number USING gin (lower(number) public.gin_trgm_ops);

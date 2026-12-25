-- A published case type version never changes, so an open-ended one cannot
-- be given an end date. It stays in effect until the next version starts
-- (ADR 0054). The publish command refuses any other overlap. No two
-- versions of a case type start on the same day.
ALTER TABLE case_type_version DROP CONSTRAINT case_type_version_court_id_case_type_code_effective_excl;
CREATE UNIQUE INDEX case_type_version_start ON case_type_version (court_id, case_type_code, lower(effective));

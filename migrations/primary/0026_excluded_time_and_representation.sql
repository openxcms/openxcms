-- Time excluded from speedy trial, and when each lawyer's representation
-- starts, ends or is limited (docs/requirements: CR-38, SH-87).

-- One period for one defendant, written by internal/domain/criminal. Both
-- days are excluded. A period without a last day is still running. A period
-- entered by mistake is voided with a reason and stays on the record.
CREATE TABLE criminal_excluded_time (
    case_id       uuid   NOT NULL REFERENCES court_case,
    period_key    text   NOT NULL,
    defendant     text   NOT NULL,
    first_day     date   NOT NULL,
    last_day      date,
    reason        text   NOT NULL CHECK (reason <> ''),
    requested_by  text   NOT NULL CHECK (requested_by <> ''),   -- a participant's key, or court
    ordered_on    date   NOT NULL,
    order_document text  NOT NULL CHECK (order_document <> ''),
    voided_on     date,
    void_reason   text   CHECK (void_reason <> ''),
    case_event_id bigint NOT NULL REFERENCES case_event,       -- the event that entered it
    PRIMARY KEY (case_id, period_key),
    CHECK (last_day >= first_day),
    CHECK ((voided_on IS NULL) = (void_reason IS NULL))
);

-- from_at and until_at say when the court entered and ended an appearance,
-- and still decide what the lawyer may read. These dates say when the lawyer
-- represented the person. Both days count.
ALTER TABLE appearance
    ADD COLUMN scope        text NOT NULL DEFAULT 'full' CHECK (scope IN ('full', 'limited')),
    ADD COLUMN limited_to   text CHECK (limited_to <> ''),
    ADD COLUMN effective_on date,
    ADD COLUMN ended_on     date;
UPDATE appearance a SET effective_on = (a.from_at AT TIME ZONE c.time_zone)::date, ended_on = (a.until_at AT TIME ZONE c.time_zone)::date
    FROM court_case k JOIN court c USING (court_id) WHERE k.case_id = a.case_id;
ALTER TABLE appearance
    ALTER COLUMN effective_on SET NOT NULL,
    ADD CHECK (ended_on >= effective_on),
    ADD CHECK ((ended_on IS NULL) = (withdrawn_event_id IS NULL)),
    ADD CHECK ((scope = 'limited') = (limited_to IS NOT NULL));

-- representation_on: whether a lawyer represented the participant on a day,
-- such as the day of a hearing: full, limited or none.
CREATE FUNCTION representation_on(p_case uuid, p_participant text, p_day date) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(min(scope), 'none') FROM appearance   -- full sorts before limited
    WHERE case_id = p_case AND participant_key = p_participant
      AND effective_on <= p_day AND (ended_on IS NULL OR ended_on >= p_day)
$$;

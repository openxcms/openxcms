-- The arrest behind each count, and the parts of a jail term
-- (docs/requirements/criminal.md: CR-64, CR-68), written by
-- internal/domain/criminal.

-- Every entry is kept, in order. The last one is current. A count without an
-- arrest says why, so none is left unexplained.
CREATE TABLE criminal_arrest (
    case_id          uuid    NOT NULL,
    count_key        text    NOT NULL,
    seq              integer NOT NULL,
    recorded_on      date    NOT NULL,
    kind             text    NOT NULL CHECK (kind IN ('filed', 'added', 'correction')),
    arrest_number    text    CHECK (arrest_number <> ''),
    agency           text    CHECK (agency <> ''),
    incident_number  text    CHECK (incident_number <> ''),
    no_arrest_reason text    CHECK (no_arrest_reason <> ''),
    reason           text    CHECK (reason <> ''),
    case_event_id    bigint  NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, count_key, seq),
    FOREIGN KEY (case_id, count_key) REFERENCES criminal_count,
    CHECK ((arrest_number IS NULL) = (agency IS NULL)),
    CHECK ((arrest_number IS NULL) <> (no_arrest_reason IS NULL)),
    CHECK ((kind = 'correction') = (reason IS NOT NULL))
);

-- The part of the jail term that is not served now. A stayed term was
-- suspended as a whole.
ALTER TABLE criminal_sentence ADD COLUMN suspended_days integer NOT NULL DEFAULT 0;
UPDATE criminal_sentence SET suspended_days = jail_days WHERE jail_stayed;
ALTER TABLE criminal_sentence ADD CHECK (suspended_days BETWEEN 0 AND jail_days);

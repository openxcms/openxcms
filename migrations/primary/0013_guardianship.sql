-- Guardianship and conservatorship records (docs/database-model.md,
-- practice-specific tables), written by internal/domain/guardianship.
-- One protected person can have several appointments over time; a
-- substitution ends one and starts the next, so the court can show who was
-- responsible on any day.
CREATE TABLE gc_appointment (
    case_id          uuid      NOT NULL REFERENCES court_case,
    appointment_key  text      NOT NULL,
    protected_person text      NOT NULL,          -- participant key
    fiduciaries      text[]    NOT NULL CHECK (cardinality(fiduciaries) >= 1),
    powers           text[]    NOT NULL,
    effective        daterange NOT NULL CHECK (NOT isempty(effective)),
    order_document   uuid      REFERENCES document_version,
    case_event_id    bigint    NOT NULL REFERENCES case_event,  -- the event that last changed it
    PRIMARY KEY (case_id, appointment_key),
    -- One appointment in effect at a time.
    EXCLUDE USING gist (case_id WITH =, effective WITH &&)
);

-- Filing intake, continued (roadmap step 4, ADR 0025): the examiner's
-- review a packet may require, documents the court issues for a filing
-- before it is accepted, the case number those documents name, and the
-- open case a filing goes into.
ALTER TABLE filing
    ADD COLUMN review         text NOT NULL DEFAULT '' CHECK (review IN ('', 'pending', 'questioned', 'recommended')),
    ADD COLUMN reviewer       uuid REFERENCES app_user,
    ADD COLUMN findings       text CHECK (char_length(findings) <= 2000),
    ADD COLUMN case_id        uuid REFERENCES court_case,  -- the open case it files into, or the case accepting it opened
    ADD COLUMN case_number    text,                        -- named on issued documents before the case opens
    ADD COLUMN issued_at      timestamptz,
    ADD COLUMN hearing_on     date,                        -- the first hearing its issued documents name
    ADD CONSTRAINT filing_recommended CHECK ((review = 'recommended') = (reviewer IS NOT NULL AND findings IS NOT NULL));

ALTER TABLE filing_document
    DROP CONSTRAINT filing_document_kind_check,
    DROP CONSTRAINT filing_document_check,
    ADD COLUMN issue_label text CHECK (issue_label IN ('Issued', 'Generated for signature')),
    ADD CONSTRAINT filing_document_kind_check CHECK (kind IN ('form', 'attachment', 'issued')),
    ADD CONSTRAINT filing_document_form_check CHECK ((kind IN ('form', 'issued')) = (form_code IS NOT NULL AND form_edition IS NOT NULL)),
    ADD CONSTRAINT filing_document_issued_check CHECK ((kind = 'issued') = (issue_label IS NOT NULL));

-- One scheduled hearing per case and purpose at a time is checked by the
-- command; a hearing without an outcome is scheduled.
CREATE INDEX hearing_case ON hearing (case_id);
CREATE INDEX calendar_session_at ON calendar_session (court_id, starts_at);

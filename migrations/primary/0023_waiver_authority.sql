-- Signed decisions are facts. Older documents without structured
-- authority cannot support an automatic adjustment (ADR 0043).
ALTER TABLE court_order
    ADD COLUMN waiver_decision text CHECK (waiver_decision IN ('granted','granted_partly','denied')),
    ADD COLUMN waiver_limit_usd_cents bigint CHECK (waiver_limit_usd_cents > 0),
    ADD CHECK ((waiver_decision IS NOT DISTINCT FROM 'granted_partly') = (waiver_limit_usd_cents IS NOT NULL));

-- Freeze the set of obligations covered at signing, including when
-- additional fees are later assessed for the same participant.
CREATE TABLE waiver_scope (
    order_id uuid NOT NULL REFERENCES court_order,
    obligation_id uuid NOT NULL REFERENCES obligation,
    PRIMARY KEY (order_id, obligation_id)
);

CREATE VIEW available_waiver AS
    SELECT o.order_id, o.case_id, o.document_version_id, o.archival_version_id, o.title,
           o.waiver_limit_usd_cents - COALESCE((
               SELECT sum(e.amount) FROM ledger_transaction t JOIN ledger_entry e USING (transaction_id)
               WHERE t.order_document = o.document_version_id AND t.kind = 'waiver'
                 AND e.account_code = 'waived.fees'
                 AND NOT EXISTS (SELECT FROM ledger_transaction r WHERE r.reverses = t.transaction_id)
           ), 0)::bigint AS remaining
    FROM court_order o
    WHERE o.entered_event_id IS NOT NULL AND o.waiver_decision IN ('granted','granted_partly');

-- Clerk work on a filing before it is accepted (roadmap step 4, filing
-- intake): who it is assigned to, and why it was returned. The filing row
-- is current state; audit_entry keeps who did what.
ALTER TABLE filing
    ADD COLUMN assignee      uuid REFERENCES app_user,
    ADD COLUMN return_reason text CHECK (char_length(return_reason) <= 2000),
    ADD COLUMN decided_at    timestamptz,
    ADD CONSTRAINT filing_returned_has_reason CHECK (status <> 'returned' OR return_reason IS NOT NULL),
    ADD CONSTRAINT filing_decided CHECK ((status = 'received') = (decided_at IS NULL));

CREATE INDEX filing_waiting ON filing (queue, received_at DESC) WHERE status = 'received';

-- The API reads recently handed-off record changes and notices to push them
-- to open sockets (ADR 0019, ADR 0026), by handoff time.
CREATE INDEX delivery_handed_off ON delivery (handed_off_at);

-- W3C trace context (traceparent) carried with each command and outgoing
-- message, so one OpenTelemetry trace spans API, queue, processor, primary
-- commit, outbox, and delivery (operations.md, Observability). It names a
-- trace, never case data.
ALTER TABLE command ADD COLUMN traceparent text CHECK (traceparent ~ '^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$');
ALTER TABLE delivery ADD COLUMN traceparent text CHECK (traceparent ~ '^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$');

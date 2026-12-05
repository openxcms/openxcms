-- W3C trace context of the command that wrote an outbox row, handed off
-- with it to delivery (operations.md, Observability).
ALTER TABLE outbox ADD COLUMN traceparent text CHECK (traceparent ~ '^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$');

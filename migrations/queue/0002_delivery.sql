-- Outgoing messages handed off from the primary's outbox (ADR 0005). The
-- processor copies each outbox row here after the primary commits; delivery
-- workers send them and record every attempt. The outbox ID makes the
-- handoff idempotent: copying a row twice leaves one delivery.
CREATE TABLE delivery (
    outbox_id       bigint      PRIMARY KEY,
    topic           text        NOT NULL,
    payload         jsonb       NOT NULL,
    command_id      uuid        NOT NULL,
    correlation_id  text,
    created_at      timestamptz NOT NULL,   -- when the primary wrote it
    handed_off_at   timestamptz NOT NULL DEFAULT now(),
    state           text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sent', 'dead')),
    attempts        integer     NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz,
    CHECK ((state = 'sent') = (sent_at IS NOT NULL))
);

CREATE INDEX delivery_pending ON delivery (next_attempt_at) WHERE state = 'pending';

CREATE TABLE delivery_attempt (
    outbox_id bigint      NOT NULL REFERENCES delivery ON DELETE CASCADE,
    attempt   integer     NOT NULL,
    at        timestamptz NOT NULL DEFAULT now(),
    ok        boolean     NOT NULL,
    error     text        CHECK (char_length(error) <= 2000),
    PRIMARY KEY (outbox_id, attempt)
);

CREATE FUNCTION delivery_notify() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('natcms_delivery_ready', NEW.topic);
    RETURN NULL;
END $$;

CREATE TRIGGER delivery_notify AFTER INSERT ON delivery FOR EACH ROW EXECUTE FUNCTION delivery_notify();

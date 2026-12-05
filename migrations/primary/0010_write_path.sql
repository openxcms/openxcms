-- The write path on the primary (ADRs 0002, 0003, 0005). Written only by the
-- command processor, one transaction per command.

-- Every command the processor finished, under its idempotency key: the
-- submitting authority and the caller's request ID. A redelivered command
-- finds its receipt and returns the recorded outcome without applying its
-- effects again; reuse of a request ID with other content is a conflict.
CREATE TABLE command_receipt (
    authority      text        NOT NULL,
    request_id     text        NOT NULL,
    content_sha256 bytea       NOT NULL CHECK (octet_length(content_sha256) = 32),
    command_id     uuid        NOT NULL UNIQUE,
    command_type   text        NOT NULL,
    outcome        text        NOT NULL CHECK (outcome IN ('committed', 'rejected')),
    reason         text        CHECK (outcome <> 'rejected' OR reason IS NOT NULL),
    result         jsonb,
    committed_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (authority, request_id)
);

-- Fencing (operations.md): a processor that takes a partition over raises
-- its generation here before it claims anything. A commit carrying an older
-- generation fails, so a stale worker whose queue lock was lost cannot
-- commit out of order, even if its primary session survives.
CREATE TABLE partition_fence (
    partition  integer PRIMARY KEY CHECK (partition BETWEEN 0 AND 63),
    generation bigint  NOT NULL DEFAULT 0
);

INSERT INTO partition_fence (partition) SELECT generate_series(0, 63);

-- The exact bytes received, generated, signed, or released. The bytes are in
-- object storage (write-once); this row holds their reference and digest.
-- Versions are immutable.
CREATE TABLE document_version (
    document_version_id uuid        PRIMARY KEY,
    storage_ref         text        NOT NULL CHECK (storage_ref ~ '^sha256:[0-9a-f]{64}$'),
    sha256              bytea       NOT NULL CHECK (octet_length(sha256) = 32),
    media_type          text        NOT NULL CHECK (media_type ~ '^[a-z]+/[A-Za-z0-9.+-]+$'),
    byte_size           bigint      NOT NULL CHECK (byte_size > 0),
    file_name           text        NOT NULL CHECK (file_name <> '' AND char_length(file_name) <= 200),
    command_id          uuid        NOT NULL,  -- the transaction that stored it
    created_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (storage_ref = 'sha256:' || encode(sha256, 'hex'))
);

-- A packet received from the court forms page (filing intake; ECF receipt).
-- Review and docketing outcomes are recorded later against the filing.
CREATE SEQUENCE filing_receipt_seq;

CREATE TABLE filing (
    filing_id      uuid        PRIMARY KEY,         -- assigned by the API; the command's partition key
    receipt_number text        NOT NULL UNIQUE,     -- given to the filer, such as WEB-20261203-0001
    packet_code    text        NOT NULL,
    caption        text        NOT NULL CHECK (char_length(caption) <= 500),
    filer_name     text        NOT NULL CHECK (char_length(filer_name) <= 300),
    lang           text,
    submitted_by   uuid        NOT NULL REFERENCES app_user,
    queue          text        NOT NULL,            -- the work queue it waits in
    status         text        NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'accepted', 'returned')),
    confidential   boolean     NOT NULL DEFAULT false,
    received_at    timestamptz NOT NULL,
    command_id     uuid        NOT NULL UNIQUE,     -- the transaction ID printed on its .form documents
    revision       integer     NOT NULL DEFAULT 1
);

CREATE TABLE filing_document (
    filing_id           uuid    NOT NULL REFERENCES filing,
    position            integer NOT NULL CHECK (position >= 1),
    kind                text    NOT NULL CHECK (kind IN ('form', 'attachment')),
    title               text    NOT NULL CHECK (title <> '' AND char_length(title) <= 300),
    form_code           text,
    form_edition        integer,
    confidential        boolean NOT NULL DEFAULT false,
    document_version_id uuid    NOT NULL REFERENCES document_version,
    PRIMARY KEY (filing_id, position),
    CHECK ((kind = 'form') = (form_code IS NOT NULL AND form_edition IS NOT NULL))
);

-- Who did what, when, under which command. Append-only.
CREATE TABLE audit_entry (
    audit_id       bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at             timestamptz NOT NULL DEFAULT now(),
    actor          text        NOT NULL,
    action         text        NOT NULL,
    table_name     text        NOT NULL,
    row_id         text        NOT NULL,
    command_id     uuid        NOT NULL,
    correlation_id text
);

CREATE INDEX audit_entry_row ON audit_entry (table_name, row_id);

-- Outgoing messages, written in the same transaction as the change they
-- announce (ADR 0005). The processor copies them to the queue database's
-- delivery table after commit, then marks them handed off.
CREATE TABLE outbox (
    outbox_id      bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic          text        NOT NULL CHECK (topic ~ '^[a-z][A-Za-z]*(\.[a-z][A-Za-z]*)*$'),
    payload        jsonb       NOT NULL,
    command_id     uuid        NOT NULL,
    correlation_id text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    handed_off_at  timestamptz
);

CREATE INDEX outbox_pending ON outbox (outbox_id) WHERE handed_off_at IS NULL;

-- The record's history does not change: receipts, document versions, and
-- audit entries are append-only.
CREATE FUNCTION append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE = 'integrity_constraint_violation';
END $$;

CREATE TRIGGER command_receipt_append_only BEFORE UPDATE OR DELETE ON command_receipt FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER document_version_append_only BEFORE UPDATE OR DELETE ON document_version FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER audit_entry_append_only BEFORE UPDATE OR DELETE ON audit_entry FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER filing_document_append_only BEFORE UPDATE OR DELETE ON filing_document FOR EACH ROW EXECUTE FUNCTION append_only();

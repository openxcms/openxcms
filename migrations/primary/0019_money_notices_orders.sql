-- Roadmap step 7: money, notices and service, archival renditions, and
-- signed orders (ADR 0031 and ADR 0032).

-- ---------------------------------------------------------------- Ledger (ADR 0031)

-- The court's chart of accounts. Amounts in ledger_entry are signed minor
-- units: a debit is positive, a credit negative, and each transaction sums
-- to zero in each currency.
CREATE TABLE ledger_account (
    account_code text PRIMARY KEY CHECK (account_code ~ '^[a-z][a-z0-9_.]*$'),
    kind         text NOT NULL CHECK (kind IN ('asset', 'liability', 'revenue', 'contra_revenue')),
    title        text NOT NULL
);

INSERT INTO ledger_account VALUES
    ('receivable',          'asset',          'Fees and costs owed to the court'),
    ('cash.undeposited',    'asset',          'Payments received, not yet deposited'),
    ('unapplied',           'liability',      'Payments not yet applied to an obligation'),
    ('revenue.fees',        'revenue',        'Filing fees and costs'),
    ('waived.fees',         'contra_revenue', 'Fees waived by order');

-- Something a payer owes the court on a case, such as a filing fee: what
-- the workspace's Payments view calls an account. Its balance is the sum
-- of its receivable entries, never a stored number.
CREATE TABLE obligation (
    obligation_id uuid        PRIMARY KEY,
    case_id       uuid        NOT NULL REFERENCES court_case,
    fee_code      text        NOT NULL CHECK (fee_code ~ '^[A-Z][A-Z0-9_-]{0,63}$'),
    description   text        NOT NULL CHECK (description <> '' AND char_length(description) <= 200),
    payer_key     text,       -- the case's participant key for the payer, when a participant
    payer_name    text        NOT NULL CHECK (payer_name <> '' AND char_length(payer_name) <= 300),
    currency      text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    authority     text        NOT NULL CHECK (authority <> ''),
    filing_id     uuid        REFERENCES filing,
    created_at    timestamptz NOT NULL,
    command_id    uuid        NOT NULL
);
CREATE INDEX obligation_by_case ON obligation (case_id);
-- One filing fee per filing and fee: a redelivered acceptance cannot assess twice.
CREATE UNIQUE INDEX obligation_once_per_filing ON obligation (filing_id, fee_code) WHERE filing_id IS NOT NULL;

-- A payment received: cash, check, money order, or card through the
-- processor's hosted page. Card numbers never reach the court; only the
-- processor's token, the last four digits, and its transaction ID.
CREATE TABLE payment (
    payment_id               uuid        PRIMARY KEY,
    case_id                  uuid        NOT NULL REFERENCES court_case,
    payer_name               text        NOT NULL CHECK (payer_name <> '' AND char_length(payer_name) <= 300),
    method                   text        NOT NULL CHECK (method IN ('cash', 'check', 'money_order', 'card')),
    amount                   bigint      NOT NULL CHECK (amount > 0),
    currency                 text        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    processor                text        CHECK (processor ~ '^[a-z][a-z0-9_-]{0,63}$'),
    processor_transaction_id text        CHECK (char_length(processor_transaction_id) BETWEEN 1 AND 100),
    card_token               text        CHECK (char_length(card_token) BETWEEN 1 AND 200),
    card_last4               text        CHECK (card_last4 ~ '^[0-9]{4}$'),
    check_number             text        CHECK (check_number ~ '^[0-9A-Za-z-]{1,20}$'),
    receipt_number           text        NOT NULL UNIQUE,
    received_at              timestamptz NOT NULL,
    command_id               uuid        NOT NULL,
    -- A processor's callback replayed twice cannot make two receipts.
    UNIQUE (processor, processor_transaction_id),
    CHECK (method <> 'card' OR (processor IS NOT NULL AND processor_transaction_id IS NOT NULL AND card_last4 IS NOT NULL)),
    CHECK (method = 'card' OR (card_token IS NULL AND card_last4 IS NULL))
);

-- One balanced movement of money, with its authority: the fee schedule
-- entry, the waiver order, or the receipt. Corrections are reversals:
-- new transactions that negate the original, which is reversed only once.
CREATE TABLE ledger_transaction (
    transaction_id uuid        PRIMARY KEY,
    seq            bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,  -- posting order
    kind           text        NOT NULL CHECK (kind IN ('assessment', 'waiver', 'payment', 'allocation', 'reversal')),
    case_id        uuid        NOT NULL REFERENCES court_case,
    obligation_id  uuid        REFERENCES obligation,
    payment_id     uuid        REFERENCES payment,
    authority      text        NOT NULL CHECK (authority <> '' AND char_length(authority) <= 300),
    order_document uuid        REFERENCES document_version,
    reverses       uuid        UNIQUE REFERENCES ledger_transaction,
    memo           text        CHECK (char_length(memo) <= 500),
    posted_on      date        NOT NULL,   -- the court day it is booked on
    posted_at      timestamptz NOT NULL,
    actor          text        NOT NULL,
    command_id     uuid        NOT NULL,
    CHECK ((kind = 'reversal') = (reverses IS NOT NULL)),
    CHECK (kind <> 'waiver' OR order_document IS NOT NULL)
);
CREATE INDEX ledger_transaction_by_case ON ledger_transaction (case_id, posted_at);

CREATE TABLE ledger_entry (
    transaction_id uuid   NOT NULL REFERENCES ledger_transaction,
    line           smallint NOT NULL CHECK (line >= 1),
    account_code   text   NOT NULL REFERENCES ledger_account,
    obligation_id  uuid   REFERENCES obligation,
    payment_id     uuid   REFERENCES payment,
    amount         bigint NOT NULL CHECK (amount <> 0),
    currency       text   NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    PRIMARY KEY (transaction_id, line),
    -- A receivable is always some obligation's; unapplied money is some payment's.
    CHECK (account_code <> 'receivable' OR obligation_id IS NOT NULL),
    CHECK (account_code <> 'unapplied' OR payment_id IS NOT NULL)
);
CREATE INDEX ledger_entry_by_obligation ON ledger_entry (obligation_id) WHERE obligation_id IS NOT NULL;
CREATE INDEX ledger_entry_by_payment ON ledger_entry (payment_id) WHERE payment_id IS NOT NULL;

-- Each transaction balances in each currency, checked at commit.
CREATE FUNCTION ledger_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM ledger_entry WHERE transaction_id = NEW.transaction_id GROUP BY currency HAVING sum(amount) <> 0) THEN
        RAISE EXCEPTION 'ledger transaction % does not balance', NEW.transaction_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ledger_entry_balanced AFTER INSERT ON ledger_entry
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ledger_balanced();

CREATE TRIGGER obligation_append_only BEFORE UPDATE OR DELETE ON obligation FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER payment_append_only BEFORE UPDATE OR DELETE ON payment FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER ledger_transaction_append_only BEFORE UPDATE OR DELETE ON ledger_transaction FOR EACH ROW EXECUTE FUNCTION append_only();
CREATE TRIGGER ledger_entry_append_only BEFORE UPDATE OR DELETE ON ledger_entry FOR EACH ROW EXECUTE FUNCTION append_only();

-- Balances computed from the ledger.
CREATE VIEW obligation_balance AS
    SELECT o.obligation_id, o.case_id, o.currency,
           COALESCE(sum(e.amount) FILTER (WHERE e.account_code = 'receivable'), 0) AS balance_due
    FROM obligation o LEFT JOIN ledger_entry e ON e.obligation_id = o.obligation_id
    GROUP BY o.obligation_id;

CREATE VIEW payment_unapplied AS
    SELECT p.payment_id, p.case_id, p.currency,
           -COALESCE(sum(e.amount) FILTER (WHERE e.account_code = 'unapplied'), 0) AS unapplied
    FROM payment p LEFT JOIN ledger_entry e ON e.payment_id = p.payment_id
    GROUP BY p.payment_id;

-- ---------------------------------------------------------------- Addresses

-- A party's mailing address, historized like names (docs/historization.md).
CREATE TABLE party_address (
    party_address_id uuid      PRIMARY KEY,
    party_id         uuid      NOT NULL REFERENCES party,
    purpose          text      NOT NULL CHECK (purpose IN ('mailing')),
    address          text      NOT NULL CHECK (address <> '' AND char_length(address) <= 500),
    valid_during     daterange NOT NULL CHECK (NOT isempty(valid_during)),
    recorded_during  tstzrange NOT NULL CHECK (NOT isempty(recorded_during)),
    source_kind      text      NOT NULL CHECK (source_kind IN ('order', 'filing', 'clerk_entry', 'conversion')),
    source_id        uuid,
    authority        text,
    restriction_id   uuid,
    command_id       uuid      NOT NULL,
    EXCLUDE USING gist (party_id WITH =, purpose WITH =, valid_during WITH &&, recorded_during WITH &&)
);
CREATE INDEX party_address_party ON party_address (party_id);
CREATE TRIGGER party_address_historized BEFORE UPDATE OR DELETE ON party_address FOR EACH ROW EXECUTE FUNCTION historized_guard();
CREATE VIEW party_address_current AS SELECT * FROM party_address WHERE upper_inf(recorded_during);

-- ---------------------------------------------------------------- Renditions

-- Signed, archival, redacted, and public renditions are their own
-- immutable versions, linked to the version they were made from.
ALTER TABLE document_version
    ADD COLUMN source_version_id uuid REFERENCES document_version,
    ADD COLUMN rendition text CHECK (rendition IN ('archival', 'public', 'redacted')),
    ADD CONSTRAINT document_version_rendition_source CHECK ((rendition IS NULL) = (source_version_id IS NULL));
CREATE UNIQUE INDEX document_version_one_rendition ON document_version (source_version_id, rendition) WHERE source_version_id IS NOT NULL;

-- ---------------------------------------------------------------- Notices and service (ADR 0032)

-- A notice the court sends a case participant because of an event: by
-- the court's electronic service to a user (appearing counsel), or by mail
-- to the participant's address of record, copied here as sent.
CREATE TABLE party_notice (
    notice_id           uuid        PRIMARY KEY,
    case_id             uuid        NOT NULL REFERENCES court_case,
    case_event_id       bigint      NOT NULL REFERENCES case_event,
    purpose             text        NOT NULL CHECK (purpose ~ '^[a-z][a-z0-9_]*$'),
    participant_key     text        NOT NULL,
    role                text        NOT NULL,
    party_id            uuid        REFERENCES party,
    user_id             uuid        REFERENCES app_user,
    recipient_name      text        NOT NULL CHECK (recipient_name <> ''),
    method              text        NOT NULL CHECK (method IN ('electronic', 'mail', 'none')),
    address             text,
    document_version_id uuid        REFERENCES document_version,
    created_at          timestamptz NOT NULL,
    command_id          uuid        NOT NULL,
    CHECK (method <> 'electronic' OR user_id IS NOT NULL),
    CHECK ((method = 'mail') = (address IS NOT NULL))
);
CREATE INDEX party_notice_by_case ON party_notice (case_id, created_at);
CREATE TRIGGER party_notice_append_only BEFORE UPDATE OR DELETE ON party_notice FOR EACH ROW EXECUTE FUNCTION append_only();

-- Proof that a document or notice was served on a participant: by the
-- court (electronic service, mailing confirmed by the mail house) or by
-- a server whose proof of service the clerk records.
CREATE TABLE service_record (
    service_id          uuid        PRIMARY KEY,
    case_id             uuid        NOT NULL REFERENCES court_case,
    notice_id           uuid        UNIQUE REFERENCES party_notice,
    participant_key     text        NOT NULL,
    party_id            uuid        REFERENCES party,
    document_version_id uuid        REFERENCES document_version,
    method              text        NOT NULL CHECK (method IN ('electronic', 'mail', 'personal', 'substituted')),
    served_on           date        NOT NULL,
    served_by           text        NOT NULL CHECK (served_by <> '' AND char_length(served_by) <= 200),
    proof_document      uuid        REFERENCES document_version,
    recorded_at         timestamptz NOT NULL,
    actor               text        NOT NULL,
    command_id          uuid        NOT NULL
);
CREATE INDEX service_record_by_case ON service_record (case_id);
CREATE TRIGGER service_record_append_only BEFORE UPDATE OR DELETE ON service_record FOR EACH ROW EXECUTE FUNCTION append_only();

-- ---------------------------------------------------------------- Signed orders (ADR 0032)

-- An order a judicial officer completed and signed in the workspace. The
-- clerk enters it, which runs its case type event; until then it waits.
CREATE TABLE court_order (
    order_id            uuid        PRIMARY KEY,
    case_id             uuid        NOT NULL REFERENCES court_case,
    packet_code         text        NOT NULL,
    form_code           text        NOT NULL,
    form_edition        integer     NOT NULL,
    event_code          text        CHECK (event_code ~ '^[a-z][a-z0-9_]*$'),  -- none: entered as a docket entry only
    title               text        NOT NULL,
    confidential        boolean     NOT NULL,
    document_version_id uuid        NOT NULL REFERENCES document_version,
    archival_version_id uuid        NOT NULL REFERENCES document_version,
    signed_by           uuid        NOT NULL REFERENCES app_user,
    signature           text        NOT NULL CHECK (signature <> ''),
    signed_at           timestamptz NOT NULL,
    signed_event_id     bigint      NOT NULL REFERENCES case_event,
    entered_event_id    bigint      REFERENCES case_event,
    entered_at          timestamptz,
    command_id          uuid        NOT NULL,
    CHECK ((entered_event_id IS NULL) = (entered_at IS NULL))
);
CREATE INDEX court_order_by_case ON court_order (case_id, signed_at);

-- A signed order changes once: when it is entered.
CREATE FUNCTION court_order_entered_once() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR OLD.entered_event_id IS NOT NULL
       OR (to_jsonb(NEW) - 'entered_event_id' - 'entered_at') <> (to_jsonb(OLD) - 'entered_event_id' - 'entered_at') THEN
        RAISE EXCEPTION 'a signed order changes only when it is entered' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER court_order_entered BEFORE UPDATE OR DELETE ON court_order FOR EACH ROW EXECUTE FUNCTION court_order_entered_once();

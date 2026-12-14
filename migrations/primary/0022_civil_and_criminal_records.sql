-- Civil and criminal records (docs/requirements/civil.md and criminal.md),
-- written by internal/domain/civil and internal/domain/criminal.
-- Nothing here is deleted: a judgment is satisfied, a count is amended,
-- and the history stays.

-- A deadline can bind one participant, such as one defendant's response.
ALTER TABLE deadline ADD COLUMN responsible_participant text;

-- One defendant's service and response (CV-02..CV-04).
CREATE TABLE civil_service (
    case_id            uuid    NOT NULL REFERENCES court_case,
    defendant          text    NOT NULL,          -- participant key
    served_on          date,
    method             text,
    answered_on        date,
    default_requested  boolean NOT NULL DEFAULT false,
    default_entered_on date,
    case_event_id      bigint  NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, defendant),
    CHECK (NOT (answered_on IS NOT NULL AND default_requested))
);

-- A money judgment (CV-30..CV-35). Amounts are integer minor units.
CREATE TABLE civil_judgment (
    case_id       uuid     NOT NULL REFERENCES court_case,
    judgment_key  text     NOT NULL,
    kind          text     NOT NULL CHECK (kind IN ('default', 'summary', 'trial', 'stipulated', 'arbitration')),
    creditor      text     NOT NULL,              -- participant key
    entered_on    date     NOT NULL,
    document      uuid     REFERENCES document_version,
    currency      char(3)  NOT NULL,
    principal     bigint   NOT NULL CHECK (principal > 0),
    costs         bigint   NOT NULL CHECK (costs >= 0),
    interest      bigint   NOT NULL CHECK (interest >= 0),
    case_event_id bigint   NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, judgment_key)
);

CREATE TABLE civil_judgment_debtor (
    case_id       uuid    NOT NULL,
    judgment_key  text    NOT NULL,
    participant   text    NOT NULL,
    liability     text    NOT NULL CHECK (liability IN ('joint_and_several', 'several')),
    share         bigint  NOT NULL DEFAULT 0 CHECK (share >= 0),
    discharged_on date,
    written_off   bigint  NOT NULL DEFAULT 0 CHECK (written_off >= 0),
    PRIMARY KEY (case_id, judgment_key, participant),
    FOREIGN KEY (case_id, judgment_key) REFERENCES civil_judgment,
    CHECK ((liability = 'several') = (share > 0))
);

CREATE TABLE civil_judgment_payment (
    case_id       uuid   NOT NULL,
    judgment_key  text   NOT NULL,
    payment_key   text   NOT NULL,
    paid_on       date   NOT NULL,
    minor         bigint NOT NULL CHECK (minor > 0),
    paid_by       text,
    case_event_id bigint NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, judgment_key, payment_key),
    FOREIGN KEY (case_id, judgment_key) REFERENCES civil_judgment
);

-- A writ of execution or garnishment (CV-33).
CREATE TABLE civil_writ (
    case_id       uuid   NOT NULL REFERENCES court_case,
    writ_key      text   NOT NULL,
    judgment_key  text   NOT NULL,
    kind          text   NOT NULL CHECK (kind IN ('execution', 'garnishment')),
    against       text   NOT NULL,
    issued_on     date   NOT NULL,
    returned_on   date,
    collected     bigint NOT NULL DEFAULT 0 CHECK (collected >= 0),
    case_event_id bigint NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, writ_key),
    FOREIGN KEY (case_id, judgment_key) REFERENCES civil_judgment
);

-- A count against one defendant (CR-03, CR-08). The original charge never
-- changes; the current one follows the amendments below.
CREATE TABLE criminal_count (
    case_id            uuid    NOT NULL REFERENCES court_case,
    count_key          text    NOT NULL,
    defendant          text    NOT NULL,          -- participant key
    number             integer NOT NULL CHECK (number >= 1),
    offense_date       date    NOT NULL,
    original_statute   text    NOT NULL,
    original_level     text    NOT NULL CHECK (original_level IN ('felony', 'misdemeanor', 'infraction')),
    statute            text    NOT NULL,
    level              text    NOT NULL CHECK (level IN ('felony', 'misdemeanor', 'infraction')),
    disposition        text    CHECK (disposition IN ('convicted_plea', 'convicted_trial', 'acquitted', 'dismissed', 'nolle_prosequi', 'deferred_judgment', 'paid_without_appearance')),
    disposed_on        date,
    disposition_reason text,
    case_event_id      bigint  NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, count_key),
    UNIQUE (case_id, defendant, number),
    CHECK ((disposition IS NULL) = (disposed_on IS NULL))
);

-- Every amendment or correction, in order (CR-04).
CREATE TABLE criminal_count_change (
    case_id       uuid    NOT NULL,
    count_key     text    NOT NULL,
    seq           integer NOT NULL,
    changed_on    date    NOT NULL,
    kind          text    NOT NULL CHECK (kind IN ('amendment', 'correction')),
    from_statute  text    NOT NULL,
    from_level    text    NOT NULL,
    to_statute    text    NOT NULL,
    to_level      text    NOT NULL,
    reason        text    NOT NULL CHECK (reason <> ''),
    case_event_id bigint  NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, count_key, seq),
    FOREIGN KEY (case_id, count_key) REFERENCES criminal_count
);

-- Every plea, in order (CR-10).
CREATE TABLE criminal_plea (
    case_id       uuid    NOT NULL,
    count_key     text    NOT NULL,
    seq           integer NOT NULL,
    pleaded_on    date    NOT NULL,
    plea          text    NOT NULL CHECK (plea IN ('not_guilty', 'guilty', 'no_contest')),
    case_event_id bigint  NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, count_key, seq),
    FOREIGN KEY (case_id, count_key) REFERENCES criminal_count
);

-- The sentence on a convicted count (CR-50, CR-57).
CREATE TABLE criminal_sentence (
    case_id           uuid    NOT NULL,
    count_key         text    NOT NULL,
    imposed_on        date    NOT NULL,
    jail_days         integer NOT NULL DEFAULT 0 CHECK (jail_days >= 0),
    jail_stayed       boolean NOT NULL DEFAULT false,
    probation_months  integer NOT NULL DEFAULT 0 CHECK (probation_months >= 0),
    fine_minor        bigint  NOT NULL DEFAULT 0 CHECK (fine_minor >= 0),
    restitution_minor bigint  NOT NULL DEFAULT 0 CHECK (restitution_minor >= 0),
    currency          char(3),
    credit_days       integer NOT NULL DEFAULT 0 CHECK (credit_days >= 0),
    consecutive_to    text,
    case_event_id     bigint  NOT NULL REFERENCES case_event,
    PRIMARY KEY (case_id, count_key),
    FOREIGN KEY (case_id, count_key) REFERENCES criminal_count,
    CHECK (jail_days + probation_months + fine_minor + restitution_minor > 0)
);

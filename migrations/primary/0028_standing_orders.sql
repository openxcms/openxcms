-- Warrants, bonds, protection orders, and letters: orders that stand on a
-- case until they end (docs/requirements/ui.md, UI-45). Written by
-- internal/domain/standing. Its service and its end are
-- added. It is never removed.
CREATE TABLE case_standing (
    case_id       uuid   NOT NULL REFERENCES court_case,
    standing_key  text   NOT NULL,
    kind          text   NOT NULL CHECK (kind IN ('warrant', 'bond', 'protection_order', 'letters')),
    participant   text   NOT NULL,                       -- whom it is for
    detail        text   NOT NULL CHECK (detail <> ''),
    from_on       date   NOT NULL,
    until_on      date,                                  -- its last day, if it has one
    amount_minor  bigint CHECK (amount_minor > 0),
    currency      text   CHECK (currency ~ '^[A-Z]{3}$'),
    served_on     date   CHECK (served_on >= from_on),   -- on the person it restrains
    ended_on      date,
    end_reason    text   CHECK (end_reason <> ''),
    case_event_id bigint NOT NULL REFERENCES case_event, -- the event that entered it
    PRIMARY KEY (case_id, standing_key),
    CHECK (until_on >= from_on),
    CHECK (ended_on >= from_on),
    CHECK ((amount_minor IS NULL) = (currency IS NULL)),
    CHECK ((ended_on IS NULL) = (end_reason IS NULL))
);
CREATE INDEX case_standing_open ON case_standing (case_id) WHERE ended_on IS NULL;

-- Other party records with the same name (UI-07).
CREATE INDEX party_name_legal ON party_name (lower(full_name)) WHERE name_type = 'legal';

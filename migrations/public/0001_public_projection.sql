-- The public replica (ADR 0040): the public projection's tables, and only
-- those, filled by the subscription to the primary's openxcms_public
-- publication. The columns are internal/publicreplica.Tables; the primary
-- keeps the projection's integrity, so no foreign keys here (logical
-- replication applies each row change as the primary made it, cascades
-- included). Indexes are the replica's own, for the portal's reads.
CREATE TABLE public_case (
    case_id     uuid        PRIMARY KEY,
    number      text        NOT NULL,
    caption     text        NOT NULL,
    type        text        NOT NULL,
    status      text        NOT NULL,
    filed       date        NOT NULL,
    county      text        NOT NULL,
    judge       text        NOT NULL,
    words       text        NOT NULL
);

CREATE INDEX public_case_filed ON public_case (filed DESC, number);

CREATE TABLE public_party (
    case_id     uuid        NOT NULL,
    party_id    uuid        NOT NULL,
    name        text        NOT NULL,
    role        text        NOT NULL,
    PRIMARY KEY (case_id, party_id, role)
);

CREATE INDEX public_party_party ON public_party (party_id);

CREATE TABLE public_hearing (
    hearing_id  uuid        PRIMARY KEY,
    case_id     uuid        NOT NULL,
    type        text        NOT NULL,
    starts_at   timestamptz NOT NULL,
    time_zone   text        NOT NULL,
    courtroom   text        NOT NULL,
    judge       text        NOT NULL,
    status      text        NOT NULL
);

CREATE INDEX public_hearing_case ON public_hearing (case_id, starts_at);

CREATE TABLE public_docket (
    case_id     uuid        NOT NULL,
    number      integer     NOT NULL,
    entered     date        NOT NULL,
    text        text        NOT NULL,
    PRIMARY KEY (case_id, number)
);

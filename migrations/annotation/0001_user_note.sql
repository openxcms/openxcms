-- The annotation database (ADR 0018): an organization's own notes, flags,
-- annotations, and bookmarks on court records. It is not the court record.
-- The API writes it directly, without the command queue. Each organization
-- (the court's staff, a law firm, an agency) has its own annotation
-- database, created from this migration set. Nothing here refers to a table
-- in another database by foreign key: the court's records and the users live
-- elsewhere and are identified by their IDs.
--
-- Notes that users attach to a row of another table, such as a case or a
-- party. table_name and row_id identify the row; there is no foreign key,
-- because a note can point at several tables in the court's database. The
-- CHECK lists the tables notes may be attached to; add a table there before
-- allowing notes on it.
--
-- A note is disclosed only to users who may see the row it is attached to
-- (domain model rule 3): notes on sealed or confidential records are
-- restricted with them.

CREATE TABLE user_note (
    note_id     uuid        PRIMARY KEY,
    table_name  text        NOT NULL CHECK (table_name IN ('court_case', 'party')),
    row_id      uuid        NOT NULL,
    body        text        NOT NULL CHECK (body <> '' AND char_length(body) <= 4000),
    created_at  timestamptz NOT NULL DEFAULT now(),
    user_id     uuid        NOT NULL,  -- the author, as their organization identifies them
    request_id  uuid        NOT NULL,  -- removes duplicates of the same request
    UNIQUE (user_id, request_id)
);

CREATE INDEX user_note_by_row ON user_note (table_name, row_id, created_at);
CREATE INDEX user_note_by_time ON user_note (created_at);

-- Which users have seen which notes. A note a user has not seen adds to their
-- unread notices. Authors have seen their own notes.
CREATE TABLE user_note_seen (
    note_id  uuid        NOT NULL REFERENCES user_note ON DELETE CASCADE,
    user_id  uuid        NOT NULL,
    seen_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, note_id)
);

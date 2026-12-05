-- Which records each user has opened, such as the tasks of a work queue: a
-- task is bold (new) in the user's list until they open it. The user's own
-- reading state, like user_note_seen, kept apart from the court record.
CREATE TABLE user_record_seen (
    user_id    uuid        NOT NULL,
    table_name text        NOT NULL,  -- such as task
    row_id     uuid        NOT NULL,  -- the record on the primary (no foreign key across databases)
    seen_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, table_name, row_id)
);

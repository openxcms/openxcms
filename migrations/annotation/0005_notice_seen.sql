-- Which court notices (the primary's user_notice) each user has seen: the
-- user's own state, like user_note_seen, kept apart from the court record.
CREATE TABLE user_notice_seen (
    notice_id uuid        NOT NULL,  -- user_notice on the primary (no foreign key across databases)
    user_id   uuid        NOT NULL,
    seen_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, notice_id)
);

-- Notices the court sends a user about their work (ADR 0027), such as a
-- returned filing or an examiner's questions: written by the processor in
-- the same transaction as the change, and pushed to open sockets through
-- the outbox. Whether the user has seen one is the user's own state, kept
-- in their organization's annotation database (user_notice_seen).
CREATE TABLE user_notice (
    notice_id  uuid        PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES app_user,
    text       text        NOT NULL CHECK (text <> '' AND char_length(text) <= 1000),
    created_at timestamptz NOT NULL,
    command_id uuid        NOT NULL
);

CREATE INDEX user_notice_by_user ON user_notice (user_id, created_at DESC);

-- Messages between users. A message goes to exactly one user or one group.
-- Written only by the command processor (ADR 0002); delivered instantly over
-- the events WebSocket through the outbox (ADR 0005).
--
-- Staff messages about cases may be public records or discoverable. Retention
-- and access rules for messages are an open decision (see AGENTS.md).

CREATE TABLE message (
    message_id         uuid        PRIMARY KEY,
    sender_id          uuid        NOT NULL REFERENCES app_user,
    recipient_user_id  uuid        REFERENCES app_user,
    recipient_group_id uuid        REFERENCES app_group,
    body               text        NOT NULL CHECK (body <> '' AND char_length(body) <= 4000),
    sent_at            timestamptz NOT NULL DEFAULT now(),
    request_id         uuid        NOT NULL,  -- removes duplicate deliveries of the same command
    CHECK ((recipient_user_id IS NULL) <> (recipient_group_id IS NULL)),
    CHECK (recipient_user_id IS DISTINCT FROM sender_id),
    UNIQUE (sender_id, request_id)
);

-- Direct conversations in both directions, and group conversations, newest last.
CREATE INDEX message_direct ON message (LEAST(sender_id, recipient_user_id), GREATEST(sender_id, recipient_user_id), sent_at)
    WHERE recipient_user_id IS NOT NULL;
CREATE INDEX message_group ON message (recipient_group_id, sent_at)
    WHERE recipient_group_id IS NOT NULL;

-- How far each user has read in each conversation, for unread counts.
-- A conversation is another user (direct) or a group.
CREATE TABLE message_read (
    user_id        uuid        NOT NULL REFERENCES app_user,
    peer_user_id   uuid        REFERENCES app_user,
    group_id       uuid        REFERENCES app_group,
    read_through   timestamptz NOT NULL,
    CHECK ((peer_user_id IS NULL) <> (group_id IS NULL)),
    UNIQUE NULLS NOT DISTINCT (user_id, peer_user_id, group_id)
);

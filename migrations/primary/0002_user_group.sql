-- Groups of users, such as a clerk's office team, and which users belong to them.
-- Written only by the command processor (ADR 0002).

CREATE TABLE app_group (
    group_id     uuid        PRIMARY KEY,
    name         text        NOT NULL UNIQUE CHECK (name <> ''),
    description  text,
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- UserGroup: connects users to groups. A user can belong to many groups.
CREATE TABLE user_group (
    group_id   uuid        NOT NULL REFERENCES app_group ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES app_user ON DELETE CASCADE,
    joined_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id)
);

CREATE INDEX user_group_by_user ON user_group (user_id);

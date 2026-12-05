-- Rights a user holds beyond their case-level authority, such as annotate.
CREATE TABLE user_permission (
    user_id     uuid NOT NULL REFERENCES app_user ON DELETE CASCADE,
    permission  text NOT NULL CHECK (permission ~ '^[a-z][a-zA-Z]*$'),
    granted_at  timestamptz NOT NULL DEFAULT now(),
    granted_by  uuid REFERENCES app_user,
    PRIMARY KEY (user_id, permission)
);

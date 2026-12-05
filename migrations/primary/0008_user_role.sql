-- Each user's workspace role, such as clerk, examiner, or judge. The role's
-- views, commands, dashboard tiles, and permissions are configured in the
-- workspace's role file (ui/roles/*.roles.json); the UI shows and the API
-- allows only those. A user without a row has the configuration's default
-- role. Case-level authority still comes from participation and assignment.
CREATE TABLE user_role (
    user_id     uuid PRIMARY KEY REFERENCES app_user ON DELETE CASCADE,
    role        text NOT NULL CHECK (role ~ '^[a-z][a-z0-9_]*$'),
    granted_at  timestamptz NOT NULL DEFAULT now(),
    granted_by  uuid REFERENCES app_user
);

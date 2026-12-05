-- Workspace roles held through a group: every member of the group holds them,
-- in addition to their own role (0008). A user's rights are the union of the
-- roles they hold (ui/roles/*.roles.json, docs/roles.md).
CREATE TABLE group_role (
    group_id    uuid NOT NULL REFERENCES app_group ON DELETE CASCADE,
    role        text NOT NULL CHECK (role ~ '^[a-z][a-z0-9_]*$'),
    granted_at  timestamptz NOT NULL DEFAULT now(),
    granted_by  uuid REFERENCES app_user,
    PRIMARY KEY (group_id, role)
);

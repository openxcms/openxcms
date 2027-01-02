-- User Admin (ADR 0057): accounts, groups and the court's own roles are
-- maintained from the workspace through the write path.

-- revision counts an administrator's changes, so a form that was opened
-- before someone else's change is refused rather than undoing it.
ALTER TABLE app_user  ADD COLUMN revision integer NOT NULL DEFAULT 1 CHECK (revision > 0);
ALTER TABLE app_group ADD COLUMN revision integer NOT NULL DEFAULT 1 CHECK (revision > 0);

-- Roles the court made itself. The built-in roles stay in the role file
-- (ui/roles/*.roles.json) and are not repeated here. definition is one role
-- as that file writes it: label, description, startView, views, commands,
-- tiles, permissions and objects.
CREATE TABLE workspace_role (
    role        text        PRIMARY KEY CHECK (role ~ '^[a-z][a-z0-9_]*$' AND char_length(role) <= 60),
    definition  jsonb       NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    revision    integer     NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at  timestamptz NOT NULL,
    created_by  uuid        NOT NULL REFERENCES app_user
);

-- What an administrator changed, for the record's change list. The audit
-- entry of the same command says that it happened; this says what. It is
-- append-only and outlives a deleted group or role.
CREATE TABLE access_change (
    change_id   bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    table_name  text        NOT NULL CHECK (table_name IN ('app_user', 'app_group', 'workspace_role')),
    row_id      text        NOT NULL,
    at          timestamptz NOT NULL,
    actor_id    uuid        NOT NULL REFERENCES app_user,
    what        text        NOT NULL CHECK (what <> '' AND char_length(what) <= 4000),
    command_id  uuid        NOT NULL
);

CREATE INDEX access_change_row ON access_change (table_name, row_id, change_id DESC);

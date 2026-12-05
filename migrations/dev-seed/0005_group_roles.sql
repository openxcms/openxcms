-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV.
-- Roles held through groups (migration 0009). internal/devserver/seed.go has
-- the same groups; TestDevSeedGroupsMatchServer keeps them in step.

INSERT INTO app_group (group_id, name, description) VALUES
    ('6c3e9a1f-2d4b-4f8a-b7c5-1e9d3a5f7b53', 'Hearing coordinators', 'Staff who set, move, and vacate hearings');

INSERT INTO user_group (group_id, user_id) VALUES
    ('6c3e9a1f-2d4b-4f8a-b7c5-1e9d3a5f7b53', 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22');  -- Hearing coordinators: Daniel Whitfield

INSERT INTO group_role (group_id, role) VALUES
    ('8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42', 'clerk'),                -- Intake desk
    ('6c3e9a1f-2d4b-4f8a-b7c5-1e9d3a5f7b53', 'hearing_coordinator');  -- Hearing coordinators

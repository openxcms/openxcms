-- DEVELOPMENT ONLY. Apply only when OPENXCMS_ENV=DEV. Fictional people.
-- Deployment managers may change settings in the configuration area
-- (/config/, ADR 0041): its databases and integrations. Every other active
-- staff member may view them. This is not configuration_manager (0006),
-- which publishes case type versions.

INSERT INTO app_group (group_id, name, description) VALUES
    ('44444444-5555-4666-8777-888888888888', 'Deployment managers', 'Staff who change the deployment''s databases and integrations (fictional)');

INSERT INTO group_role (group_id, role) VALUES
    ('44444444-5555-4666-8777-888888888888', 'deployment_manager');

INSERT INTO user_group (group_id, user_id) VALUES
    ('44444444-5555-4666-8777-888888888888', 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22');  -- Daniel Whitfield

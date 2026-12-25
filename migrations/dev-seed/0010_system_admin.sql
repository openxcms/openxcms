-- DEVELOPMENT ONLY. Apply only when OPENXCMS_ENV=DEV. Fictional people.
-- The System Admin is the only account that opens the configuration area
-- (/config/) and the data binder (/data/), which sign it in without asking.
-- It replaces the Deployment managers group (0009).

INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, avatar_url)
VALUES
    ('2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb', 'https://login.dev.natcms.invalid', 'mo.salah',
     'Mo Salah', 'MS', 'System Admin', 'mo.salah@dev.natcms.invalid', 'assets/avatars/mo-salah.svg');

INSERT INTO user_role (user_id, role) VALUES
    ('2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb', 'system_admin');  -- Mo Salah

DELETE FROM user_group WHERE group_id = '44444444-5555-4666-8777-888888888888';
DELETE FROM group_role WHERE group_id = '44444444-5555-4666-8777-888888888888';
DELETE FROM app_group WHERE group_id = '44444444-5555-4666-8777-888888888888';

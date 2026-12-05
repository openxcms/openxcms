-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV. Fictional people.
-- An external reader (an attorney) for the external reader service
-- (ADR 0030), and the group whose members enroll accounts and link them to
-- their sign-in (account_manager).

INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, kind)
VALUES ('3f6d2b8a-1c4e-4a7f-9b2d-8e5c1a7f4d44', 'https://login.dev.natcms.invalid', 'marcus.bellamy',
        'Marcus Bellamy', 'MB', 'Attorney', 'marcus.bellamy@dev.natcms.invalid', 'external');

INSERT INTO app_group (group_id, name, description) VALUES
    ('33333333-4444-4555-8666-777777777777', 'Account managers', 'Staff who enroll accounts and link them to their sign-in (fictional)');

INSERT INTO group_role (group_id, role) VALUES
    ('33333333-4444-4555-8666-777777777777', 'account_manager');

INSERT INTO user_group (group_id, user_id) VALUES
    ('33333333-4444-4555-8666-777777777777', '7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11');  -- Rosa Okafor

-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV. Fictional people.
-- The same three users appear in ui/preview/clerk.preview.json under
-- /api/v1/dev/users; TestDevSeedMatchesPreview keeps them in step.

INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, avatar_url)
VALUES
    ('7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11', 'https://login.dev.natcms.invalid', 'rosa.okafor',
     'Rosa Okafor', 'RO', 'Probate clerk', 'rosa.okafor@dev.natcms.invalid', 'assets/avatars/rosa-okafor.svg'),
    ('c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22', 'https://login.dev.natcms.invalid', 'daniel.whitfield',
     'Daniel Whitfield', 'DW', 'Probate examiner', 'daniel.whitfield@dev.natcms.invalid', 'assets/avatars/daniel-whitfield.svg'),
    ('5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33', 'https://login.dev.natcms.invalid', 'celia.moreno',
     'Celia Moreno', 'CM', 'Probate judge', 'celia.moreno@dev.natcms.invalid', 'assets/avatars/celia-moreno.svg');

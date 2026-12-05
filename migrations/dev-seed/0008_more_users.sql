-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV. Fictional people.
-- More workspace users, one for each other kind of court staff and for the
-- other practice areas: a court investigator for guardianship and
-- conservatorship, a family courtroom clerk, a fiscal clerk, civil and
-- criminal clerks, and family and criminal judges. They appear, in this
-- order, after the users of 0001 in ui/preview/clerk.preview.json under
-- /api/v1/dev/users; TestDevSeedMatchesPreview keeps them in step. None has
-- an individual grant (0003): those whose roles grant annotate may annotate.

INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, avatar_url)
VALUES
    ('9a4c7e21-3b5d-4f68-8c1a-2e7f4b9d0c44', 'https://login.dev.natcms.invalid', 'grace.mwangi',
     'Grace Mwangi', 'GM', 'Court investigator', 'grace.mwangi@dev.natcms.invalid', 'assets/avatars/grace-mwangi.svg'),
    ('e2b8d4f6-6c1a-4d3e-9f5b-7a0c3e8d1b55', 'https://login.dev.natcms.invalid', 'amir.haddad',
     'Amir Haddad', 'AH', 'Family courtroom clerk', 'amir.haddad@dev.natcms.invalid', 'assets/avatars/amir-haddad.svg'),
    ('4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66', 'https://login.dev.natcms.invalid', 'lucia.fernandes',
     'Lucia Fernandes', 'LF', 'Fiscal clerk', 'lucia.fernandes@dev.natcms.invalid', 'assets/avatars/lucia-fernandes.svg'),
    ('b1e5c9a7-2d4f-4e8b-b3a6-5c9f1d7e3a77', 'https://login.dev.natcms.invalid', 'kenji.nakamura',
     'Kenji Nakamura', 'KN', 'Civil clerk', 'kenji.nakamura@dev.natcms.invalid', 'assets/avatars/kenji-nakamura.svg'),
    ('6f2a8d4c-9b3e-4c7a-8d1f-3b6e0a5c2d88', 'https://login.dev.natcms.invalid', 'valentina.cruz',
     'Valentina Cruz', 'VC', 'Criminal clerk', 'valentina.cruz@dev.natcms.invalid', 'assets/avatars/valentina-cruz.svg'),
    ('0c9e3b7d-5a1f-4e2c-9b8d-6e4a2f8c1b99', 'https://login.dev.natcms.invalid', 'samuel.osei',
     'Samuel Osei', 'SO', 'Family law judge', 'samuel.osei@dev.natcms.invalid', 'assets/avatars/samuel-osei.svg'),
    ('a8d2f6b4-1c7e-4a5d-8e3b-9f1c5a7d4eaa', 'https://login.dev.natcms.invalid', 'naomi.turner',
     'Naomi Turner', 'NT', 'Criminal judge', 'naomi.turner@dev.natcms.invalid', 'assets/avatars/naomi-turner.svg');

-- Their workspace roles (ui/roles/clerk.roles.json).
INSERT INTO user_role (user_id, role) VALUES
    ('9a4c7e21-3b5d-4f68-8c1a-2e7f4b9d0c44', 'court_investigator'),  -- Grace Mwangi
    ('e2b8d4f6-6c1a-4d3e-9f5b-7a0c3e8d1b55', 'courtroom_clerk'),     -- Amir Haddad
    ('4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66', 'fiscal_clerk'),        -- Lucia Fernandes
    ('b1e5c9a7-2d4f-4e8b-b3a6-5c9f1d7e3a77', 'clerk'),               -- Kenji Nakamura
    ('6f2a8d4c-9b3e-4c7a-8d1f-3b6e0a5c2d88', 'clerk'),               -- Valentina Cruz
    ('0c9e3b7d-5a1f-4e2c-9b8d-6e4a2f8c1b99', 'judge'),               -- Samuel Osei
    ('a8d2f6b4-1c7e-4a5d-8e3b-9f1c5a7d4eaa', 'judge');               -- Naomi Turner

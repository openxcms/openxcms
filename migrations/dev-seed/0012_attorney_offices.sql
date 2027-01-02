-- DEVELOPMENT ONLY. Apply only when OPENXCMS_ENV=DEV. Fictional people.
-- External accounts for the two sample attorney offices (ADR 0059,
-- internal/office/dev.go), beside Marcus Bellamy (0007).
INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, kind) VALUES
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a01', 'https://login.dev.natcms.invalid', 'priya.raman', 'Priya Raman', 'PR', 'Attorney', 'priya.raman@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a02', 'https://login.dev.natcms.invalid', 'tomas.lindqvist', 'Tomas Lindqvist', 'TL', 'Paralegal', 'tomas.lindqvist@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a03', 'https://login.dev.natcms.invalid', 'naomi.achterberg', 'Naomi Achterberg', 'NA', 'County attorney', 'naomi.achterberg@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a04', 'https://login.dev.natcms.invalid', 'julian.osei', 'Julian Osei', 'JO', 'Attorney', 'julian.osei@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a05', 'https://login.dev.natcms.invalid', 'dana.whitlock', 'Dana Whitlock', 'DW', 'Investigator', 'dana.whitlock@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a06', 'https://login.dev.natcms.invalid', 'elena.marsh', 'Elena Marsh', 'EM', 'Victim advocate', 'elena.marsh@dev.natcms.invalid', 'external');

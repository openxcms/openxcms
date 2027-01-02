-- DEVELOPMENT ONLY. Apply only when OPENXCMS_ENV=DEV. Fictional people.
-- External accounts for the sample supervision agency (ADR 0060,
-- internal/office/dev.go), and for a person it supervises.
INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, kind) VALUES
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a07', 'https://login.dev.natcms.invalid', 'odette.farrow', 'Odette Farrow', 'OF', 'Chief probation officer', 'odette.farrow@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a08', 'https://login.dev.natcms.invalid', 'ruben.castellane', 'Ruben Castellane', 'RC', 'Supervisor', 'ruben.castellane@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a09', 'https://login.dev.natcms.invalid', 'mina.okonjo', 'Mina Okonjo', 'MO', 'Supervision officer', 'mina.okonjo@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a10', 'https://login.dev.natcms.invalid', 'theo.lindgren', 'Theo Lindgren', 'TL', 'Case manager', 'theo.lindgren@dev.natcms.invalid', 'external'),
    ('5a1e7c30-2b94-4d18-8f6a-0c3d9e5b7a11', 'https://login.dev.natcms.invalid', 'casey.ambrose', 'Casey Ambrose', 'CA', 'Supervised person', 'casey.ambrose@dev.natcms.invalid', 'external');

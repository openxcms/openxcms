-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV.
-- Workspace roles (ui/roles/clerk.roles.json); ui/preview/clerk.preview.json
-- gives the same users the same roles.

INSERT INTO user_role (user_id, role) VALUES
    ('7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11', 'clerk'),     -- Rosa Okafor
    ('c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22', 'examiner'),  -- Daniel Whitfield
    ('5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33', 'judge');     -- Celia Moreno

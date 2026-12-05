-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV.
-- In development Rosa and Daniel may annotate (ui/preview/clerk.preview.json
-- agrees). Their roles grant annotate too (ui/roles/clerk.roles.json); the
-- judge's role does not, and she has no individual grant.

INSERT INTO user_permission (user_id, permission) VALUES
    ('7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11', 'annotate'),  -- Rosa Okafor
    ('c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22', 'annotate');  -- Daniel Whitfield

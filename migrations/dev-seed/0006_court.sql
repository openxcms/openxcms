-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV.
-- The fictional pilot court on the write path (ADR 0024: the processor's
-- -court), on the fictional example calendar (definitions/calendars), and
-- the group whose members may publish case type versions to it
-- (configuration_manager, ADR 0023). The stand-in server has no use for
-- this write-path role, so its groups (internal/devserver/seed.go) leave it out.

INSERT INTO court (court_id, code, name, time_zone, calendar_code) VALUES
    ('11111111-2222-4333-8444-555555555555', 'EXAMPLE-PROBATE', 'Fictional Example Probate Court', 'America/Los_Angeles', 'example');

INSERT INTO app_group (group_id, name, description) VALUES
    ('22222222-3333-4444-8555-666666666666', 'Configuration managers', 'Staff who publish case type versions (fictional)');

INSERT INTO group_role (group_id, role) VALUES
    ('22222222-3333-4444-8555-666666666666', 'configuration_manager');

INSERT INTO user_group (group_id, user_id) VALUES
    ('22222222-3333-4444-8555-666666666666', 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22');  -- Daniel Whitfield

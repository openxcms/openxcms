-- DEVELOPMENT ONLY. Apply only when NATCMS_ENV=DEV. Fictional people and messages.
-- cmd/devserver loads the same groups (internal/devserver/seed.go);
-- TestDevSeedGroupsMatchServer keeps them in step.

INSERT INTO app_group (group_id, name, description) VALUES
    ('3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31', 'Probate team', 'Everyone working probate and guardianship matters'),
    ('8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42', 'Intake desk', 'Clerks who review incoming filings');

INSERT INTO user_group (group_id, user_id) VALUES
    ('3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31', '7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11'),  -- Probate team: Rosa Okafor
    ('3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31', 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22'),  -- Probate team: Daniel Whitfield
    ('8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42', '7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11');  -- Intake desk: Rosa Okafor

INSERT INTO message (message_id, sender_id, recipient_user_id, recipient_group_id, body, sent_at, request_id) VALUES
    ('0a1b2c3d-0000-4000-8000-000000000001', 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22', NULL, '3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31',
     'Reminder: accountings for the March calendar are due to examiners by Friday.', '2027-03-15T16:05:00-07:00', '0a1b2c3d-0000-4000-9000-000000000001'),
    ('0a1b2c3d-0000-4000-8000-000000000002', 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22', '7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11', NULL,
     'Can you check whether the Byrne inventory came in with the appraisal attachment?', '2027-03-16T08:40:00-07:00', '0a1b2c3d-0000-4000-9000-000000000002');

-- DEVELOPMENT ONLY. Apply only when OPENXCMS_ENV=DEV. Fictional people.
-- 0010 removes the Deployment managers group (0009). Messages to it go to
-- its one member, Daniel Whitfield, instead, or it could not be removed.
-- Daniel's own messages to the group go to Rosa Okafor: nobody may message
-- themself. Where 0010 has already run, this changes nothing.
UPDATE message SET recipient_group_id = NULL, recipient_user_id =
    CASE sender_id WHEN 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22' THEN '7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11'::uuid
        ELSE 'c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22' END
    WHERE recipient_group_id = '44444444-5555-4666-8777-888888888888';
DELETE FROM message_read WHERE group_id = '44444444-5555-4666-8777-888888888888';

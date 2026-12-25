-- DEVELOPMENT ONLY. Apply only when OPENXCMS_ENV=DEV. Fictional people.
-- The System Admin added in 0010 shared a real person's name. The account
-- keeps its ID and role under an invented name.

UPDATE app_user
SET oidc_subject = 'maren.solvik', display_name = 'Maren Solvik', email = 'maren.solvik@dev.natcms.invalid',
    avatar_url = 'assets/avatars/maren-solvik.svg'
WHERE user_id = '2c5e8b1f-4a7d-4e3c-8f6b-1d9a3e7c5bbb';

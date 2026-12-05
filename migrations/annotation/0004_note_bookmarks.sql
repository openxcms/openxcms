-- Bookmarks are user notes (0001) with is_bookmark set: a user's own mark on
-- a record they want to find again, listed on their dashboard. A bookmark
-- has no text and no column, is never a flag, and is disclosed only to its
-- author: it is not a notice and is not shown in a record's notes. Removing a
-- bookmark deletes its row.

ALTER TABLE user_note ADD COLUMN is_bookmark boolean NOT NULL DEFAULT false;

-- Text is required, except for an annotation's removal (0003) and a bookmark.
ALTER TABLE user_note DROP CONSTRAINT user_note_body_check;
ALTER TABLE user_note ADD CONSTRAINT user_note_body_check
    CHECK (char_length(body) <= 4000 AND (body <> '' OR column_name IS NOT NULL OR is_bookmark));
ALTER TABLE user_note ADD CONSTRAINT user_note_bookmark_check
    CHECK (NOT is_bookmark OR (body = '' AND column_name IS NULL AND NOT is_flag));

-- Bookmarks may also point at hearings and payment accounts; notes, flags,
-- and annotations still may not.
ALTER TABLE user_note DROP CONSTRAINT user_note_table_name_check;
ALTER TABLE user_note ADD CONSTRAINT user_note_table_name_check
    CHECK (table_name IN ('court_case', 'party', 'task')
        OR (is_bookmark AND table_name IN ('hearing', 'account')));

-- One bookmark per user and row; this index also lists a user's bookmarks.
CREATE UNIQUE INDEX user_note_bookmark ON user_note (user_id, table_name, row_id) WHERE is_bookmark;

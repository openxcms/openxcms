-- Annotations are user notes (0001) with a column name: a user's value for one
-- field of one row (table_name, row_id, column_name), shown in place of the
-- recorded value. They never change the recorded value (ADR 0013). An empty
-- body removes the annotation in effect, and the removal stays in history.

ALTER TABLE user_note ADD COLUMN column_name text;

-- The text of a note or flag is required; an annotation's value may be empty
-- (a removal). Annotations are neither flags nor addressed to anyone.
ALTER TABLE user_note DROP CONSTRAINT user_note_body_check;
ALTER TABLE user_note ADD CONSTRAINT user_note_body_check
    CHECK (char_length(body) <= 4000 AND (body <> '' OR column_name IS NOT NULL));
ALTER TABLE user_note ADD CONSTRAINT user_note_annotation_check
    CHECK (column_name IS NULL OR (NOT is_flag AND column_name ~ '^[a-zA-Z][a-zA-Z0-9_.]*$' AND char_length(body) <= 500));

-- The annotation in effect for a field is the newest one for that column.
CREATE INDEX user_note_annotation ON user_note (table_name, row_id, column_name, created_at DESC)
    WHERE column_name IS NOT NULL;

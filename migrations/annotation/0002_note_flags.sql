-- Flags are user notes (0001) that call attention to a row. A flag may name
-- users and groups to flag it to; with no recipients it is flagged to all
-- users. Anyone who may see the row sees the flag on it, but only the
-- recipients (or, with none, everyone) count it as an unread notice.

ALTER TABLE user_note ADD COLUMN is_flag boolean NOT NULL DEFAULT false;

-- Tasks (work items) can carry notes and flags too.
ALTER TABLE user_note DROP CONSTRAINT user_note_table_name_check;
ALTER TABLE user_note ADD CONSTRAINT user_note_table_name_check
    CHECK (table_name IN ('court_case', 'party', 'task'));

CREATE TABLE user_note_recipient (
    note_id   uuid NOT NULL REFERENCES user_note ON DELETE CASCADE,
    user_id   uuid,  -- a user or a group of the same organization (no foreign key: they live
    group_id  uuid,  -- in the organization's user directory, not in this database)
    CHECK ((user_id IS NULL) <> (group_id IS NULL)),
    UNIQUE NULLS NOT DISTINCT (note_id, user_id, group_id)
);

CREATE INDEX user_note_recipient_by_user ON user_note_recipient (user_id) WHERE user_id IS NOT NULL;
CREATE INDEX user_note_recipient_by_group ON user_note_recipient (group_id) WHERE group_id IS NOT NULL;

-- Recipients are only for flags. (A trigger, since a CHECK cannot read another row.)
CREATE FUNCTION user_note_recipient_is_flag() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT (SELECT is_flag FROM user_note WHERE note_id = NEW.note_id) THEN
        RAISE EXCEPTION 'recipients can be added only to flags';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER user_note_recipient_is_flag BEFORE INSERT OR UPDATE ON user_note_recipient
    FOR EACH ROW EXECUTE FUNCTION user_note_recipient_is_flag();

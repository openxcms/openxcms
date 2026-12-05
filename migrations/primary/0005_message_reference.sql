-- Cases and parties attached to a message as references, in the order added.
-- Same table_name and row_id pattern as user_note.

CREATE TABLE message_reference (
    message_id  uuid     NOT NULL REFERENCES message ON DELETE CASCADE,
    position    smallint NOT NULL CHECK (position BETWEEN 1 AND 5),
    table_name  text     NOT NULL CHECK (table_name IN ('court_case', 'party')),
    row_id      uuid     NOT NULL,
    PRIMARY KEY (message_id, position)
);

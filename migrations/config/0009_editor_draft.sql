-- One user's unsaved queries for one definition of the Data binder (ADR 0056).
-- Private working state: overwritten as they type and deleted when they save
-- or discard. No history, no rows, no results.
CREATE TABLE editor_draft (
    owner_id   uuid        NOT NULL,
    definition text        NOT NULL CHECK (char_length(definition) BETWEEN 1 AND 200),
    body       jsonb       NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, definition)
);

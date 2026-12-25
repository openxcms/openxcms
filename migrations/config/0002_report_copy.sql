-- Presentation settings only. The report API computes every result afresh.
CREATE TABLE report_copy (
    copy_id uuid NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    owner_id uuid NOT NULL,
    template text NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    initial_view text NOT NULL CHECK (initial_view IN ('dashboard','listing')),
    figures text[] NOT NULL,
    charts text[] NOT NULL,
    columns_shown text[] NOT NULL,
    view_roles text[] NOT NULL,
    edit_roles text[] NOT NULL,
    changed_by uuid NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now(),
    request_id uuid NOT NULL,
    request_digest bytea NOT NULL,
    PRIMARY KEY (copy_id, revision),
    UNIQUE (changed_by, request_id)
);

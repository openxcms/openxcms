-- Before opening, the clerk may designate the judge for the petition.
ALTER TABLE filing ADD COLUMN opening_judge uuid REFERENCES app_user;

-- The presiding assignment as of any instant, including after reassignment.
CREATE TABLE judicial_assignment (
    case_id uuid NOT NULL REFERENCES court_case,
    judge_id uuid NOT NULL REFERENCES app_user,
    assignment_role text NOT NULL CHECK (assignment_role = 'presiding'),
    from_at timestamptz NOT NULL,
    until_at timestamptz CHECK (until_at >= from_at),
    command_id uuid PRIMARY KEY,
    EXCLUDE USING gist (case_id WITH =, assignment_role WITH =, tstzrange(from_at, until_at, '[)') WITH &&)
);

-- Rebuild public case judge names from actual assignments on processor startup.
DELETE FROM public_projection_state;

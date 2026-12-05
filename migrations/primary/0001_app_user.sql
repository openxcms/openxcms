-- People who sign in to OPEN CMS: court staff, judicial officers, and
-- later attorneys and the public. Identity comes from the OIDC provider;
-- case-level authority comes from roles and assignments, not from this row.
-- Written only by the command processor (ADR 0002).

CREATE TABLE app_user (
    user_id       uuid        PRIMARY KEY,
    oidc_issuer   text        NOT NULL,
    oidc_subject  text        NOT NULL,
    display_name  text        NOT NULL CHECK (display_name <> ''),
    initials      text        NOT NULL CHECK (char_length(initials) BETWEEN 1 AND 3),
    role_title    text        NOT NULL,              -- shown in the UI, e.g. "Probate clerk"
    email         text,
    avatar_url    text,                              -- image shown in the menu bar
    status        text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (oidc_issuer, oidc_subject)
);

COMMENT ON TABLE app_user IS 'Accounts that sign in to OPEN CMS. Authority in a case comes from roles and assignments.';

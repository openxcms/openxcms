-- Signed-in sessions of the API (ADR 0029). The API keeps each OIDC
-- sign-in here, server-side, so every API instance sees the same session
-- and a session ends everywhere when the user signs out or hands over the
-- workstation. Only a SHA-256 hash of the session cookie is stored. No
-- tokens from the identity provider are kept. These rows are not the court
-- record, and the processor never reads them.

CREATE TABLE web_session (
    token_hash  bytea       PRIMARY KEY CHECK (length(token_hash) = 32),
    user_id     uuid        NOT NULL,
    issuer      text        NOT NULL,
    subject     text        NOT NULL,
    assurance   text        NOT NULL,              -- how the user signed in: acr and amr
    auth_time   timestamptz NOT NULL,              -- when they last proved who they are
    created_at  timestamptz NOT NULL DEFAULT now(),
    last_seen   timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,              -- the absolute limit
    ended_at    timestamptz,
    ended_why   text        CHECK (ended_why IN ('signout', 'replaced', 'revoked')),
    CHECK ((ended_at IS NULL) = (ended_why IS NULL))
);

CREATE INDEX web_session_user ON web_session (user_id) WHERE ended_at IS NULL;
CREATE INDEX web_session_expires ON web_session (expires_at);

-- A sign-in in progress: what the provider's callback must match. Each row
-- is used once and lives for minutes.
CREATE TABLE oidc_signin (
    state_hash  bytea       PRIMARY KEY CHECK (length(state_hash) = 32),
    nonce       text        NOT NULL,
    verifier    text        NOT NULL,
    return_to   text        NOT NULL,
    step_up     text,                              -- a session being re-verified, by its token hash (hex)
    expires_at  timestamptz NOT NULL
);

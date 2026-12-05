-- Each session belongs to the service whose OIDC client began it: the
-- staff workspace or the external reader service (ADR 0030). A session is
-- good only at that service.
ALTER TABLE web_session
    ADD COLUMN client text NOT NULL DEFAULT 'workspace' CHECK (client ~ '^[a-z]+$');

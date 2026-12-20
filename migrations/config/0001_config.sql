-- The configuration database (ADR 0041): how this deployment is set up,
-- as people see and change it in the configuration area (/config/). It
-- holds no court record. What may be configured, with each setting's type
-- and default, is the catalog (ui/config/catalog.yaml); this database holds
-- the items the catalog names, each setting's current value, and every
-- change, append-only.

-- The catalog's items, kept in step with it by the service at start-up. An
-- item the catalog drops is retired, never deleted, so its history stays.
CREATE TABLE config_item (
    item_id     text        PRIMARY KEY CHECK (item_id ~ '^[a-z][a-z0-9-]*$'),
    area_id     text        NOT NULL CHECK (area_id ~ '^[a-z][a-z0-9-]*$'),
    kind        text        NOT NULL,
    title       text        NOT NULL,
    synced_at   timestamptz NOT NULL,
    retired_at  timestamptz
);

-- Every change, one row per setting changed. A save of several settings is
-- one change set. Never updated or deleted (the service's role may only
-- insert and read).
CREATE TABLE config_change (
    change_id   bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    change_set  uuid        NOT NULL,
    item_id     text        NOT NULL REFERENCES config_item,
    key         text        NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9-]*)?$'),
    old_value   jsonb,                 -- null: the catalog's default was in effect
    new_value   jsonb       NOT NULL,
    revision    integer     NOT NULL CHECK (revision > 0),
    reason      text        NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 500),
    user_id     uuid        NOT NULL,  -- app_user on the court's databases; no foreign key across databases
    user_name   text        NOT NULL,  -- as shown when the change was made
    request_id  text        NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 100),
    changed_at  timestamptz NOT NULL,
    UNIQUE (item_id, key, revision)
);

CREATE INDEX config_change_item ON config_change (item_id, changed_at DESC);
-- A repeated save (the same user and request ID) finds its change set.
CREATE INDEX config_change_request ON config_change (user_id, request_id);

-- Each setting's current value. A setting with no row has the catalog's
-- default, at revision 0.
CREATE TABLE config_value (
    item_id     text        NOT NULL REFERENCES config_item,
    key         text        NOT NULL,
    value       jsonb       NOT NULL,
    revision    integer     NOT NULL CHECK (revision > 0),
    change_id   bigint      NOT NULL REFERENCES config_change,
    PRIMARY KEY (item_id, key)
);

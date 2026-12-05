-- The notification channels take the product's name, OPEN x CMS: the API
-- and the processor listen on openxcms_command_ready, openxcms_command_done,
-- and openxcms_delivery_ready. 0001 and 0002 stay as they ran.

CREATE OR REPLACE FUNCTION command_notify_ready() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('openxcms_command_ready', NEW.partition::text);
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION command_notify_done() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('openxcms_command_done', NEW.command_id::text);
    RETURN NULL;
END $$;

CREATE OR REPLACE FUNCTION delivery_notify() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('openxcms_delivery_ready', NEW.topic);
    RETURN NULL;
END $$;

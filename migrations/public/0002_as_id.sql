-- as_id reads an identifier a user sent, as on the primary (ADR 0066): text
-- that is not one is null, which matches no row.
CREATE FUNCTION as_id(p text) RETURNS uuid
LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE AS $$
BEGIN
    IF pg_input_is_valid(p, 'uuid') THEN
        RETURN p::uuid;
    END IF;
    RETURN NULL;
END
$$;

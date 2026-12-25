-- A saved integration extract belongs to one configured service. Existing
-- reports keep a null service reference and their dashboard settings.
ALTER TABLE report_copy
    ADD COLUMN integration_id text REFERENCES config_item(item_id),
    ADD CONSTRAINT integration_listing CHECK (integration_id IS NULL OR
        (initial_view = 'listing' AND btrim(listing_sql) <> '' AND
         cardinality(figures) = 0 AND cardinality(charts) = 0));

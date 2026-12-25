-- Each query and its field relationships travel with the layout revision.
ALTER TABLE report_copy
    ADD COLUMN listing_sql text NOT NULL DEFAULT '' CHECK (char_length(listing_sql) <= 8192),
    ADD COLUMN backlinks text[] NOT NULL DEFAULT '{}' CHECK (cardinality(backlinks) <= 64);

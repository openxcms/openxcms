-- References the primary keeps without a foreign key, such as a participant
-- key, are links too. declared marks them (internal/dataarea/links.go).
ALTER TABLE editor_link ADD COLUMN declared boolean NOT NULL DEFAULT false;
-- Each link seen from the table it points to.
CREATE VIEW editor_backlink AS
SELECT target_table AS relation_name, target_column AS column_name, constraint_name, position,
       relation_name AS source_table, column_name AS source_column, declared
FROM editor_link;

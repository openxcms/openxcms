-- Structural metadata only. Composite foreign keys retain their pair order.
CREATE TABLE editor_column (
    relation_name text NOT NULL,
    column_name text NOT NULL,
    position integer NOT NULL,
    data_type text NOT NULL,
    nullable boolean NOT NULL,
    key_position integer NOT NULL,
    PRIMARY KEY (relation_name,column_name)
);
CREATE TABLE editor_link (
    relation_name text NOT NULL,
    constraint_name text NOT NULL,
    position integer NOT NULL,
    column_name text NOT NULL,
    target_table text NOT NULL,
    target_column text NOT NULL,
    PRIMARY KEY (relation_name,constraint_name,position),
    FOREIGN KEY (relation_name,column_name) REFERENCES editor_column,
    FOREIGN KEY (target_table,target_column) REFERENCES editor_column
);
-- Schema queries are private design documents. No execution or delivery.
CREATE TABLE editor_design (
    owner_id uuid NOT NULL,
    service text NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    source_name text NOT NULL,
    statement text NOT NULL CHECK (char_length(statement) BETWEEN 1 AND 8192),
    revision integer NOT NULL,
    PRIMARY KEY (owner_id,service,name,revision)
);
CREATE TABLE editor_attribute (
    owner_id uuid NOT NULL,
    object_key text NOT NULL,
    attribute text NOT NULL,
    value text NOT NULL,
    PRIMARY KEY(owner_id,object_key,attribute)
);

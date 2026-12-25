-- A standalone extract has no deployment connection. Its source, SQL and
-- grants still belong to the same immutable revision as a report.
ALTER TABLE report_copy ADD COLUMN standalone boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT standalone_listing CHECK (NOT standalone OR
      (integration_id IS NULL AND initial_view='listing' AND btrim(listing_sql)<>''
       AND cardinality(figures)=0 AND cardinality(charts)=0));

CREATE TABLE data_schedule (
    copy_id uuid NOT NULL,
    revision integer NOT NULL,
    method text NOT NULL CHECK (method IN ('binder','email')),
    frequency text NOT NULL CHECK (frequency IN ('now','daily','weekly','monthly')),
    at_local text NOT NULL,
    weekday integer NOT NULL CHECK (weekday BETWEEN 0 AND 6),
    ordinal integer NOT NULL CHECK (ordinal BETWEEN -1 AND 5),
    next_run timestamptz,
    last_sent timestamptz,
    retry_at timestamptz,
    PRIMARY KEY (copy_id, revision),
    FOREIGN KEY (copy_id,revision) REFERENCES report_copy
);
CREATE INDEX data_schedule_due ON data_schedule(next_run) WHERE next_run IS NOT NULL;

-- A receipt stores only routing metadata. The current grants still apply
-- when opening a link, even after a delivery has succeeded.
CREATE TABLE data_link (
    copy_id uuid NOT NULL,
    revision integer NOT NULL,
    due timestamptz NOT NULL,
    user_id uuid NOT NULL,
    sent_at timestamptz NOT NULL,
    PRIMARY KEY (copy_id,revision,due,user_id),
    FOREIGN KEY (copy_id,revision) REFERENCES data_schedule
);

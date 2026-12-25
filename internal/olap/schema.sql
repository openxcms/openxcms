CREATE TABLE IF NOT EXISTS case_flow_v1
(
    case_id UUID,
    revision UInt32,
    practice LowCardinality(String),
    filed_us Int64,
    disposed_us Nullable(Int64)
)
ENGINE = MergeTree
ORDER BY (case_id, revision)

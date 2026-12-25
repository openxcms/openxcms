CREATE TABLE IF NOT EXISTS case_flow_v1
(
    case_id UUID,
    revision UInt32,
    practice LowCardinality(String),
    filed_us Int64,
    disposed_us Nullable(Int64),
    hearing_us Array(Int64),
    hearing_status Array(Enum8('scheduled' = 1, 'held' = 2, 'decided' = 3, 'continued' = 4, 'vacated' = 5)),
    CONSTRAINT aligned_hearings CHECK length(hearing_us) = length(hearing_status)
)
ENGINE = MergeTree
ORDER BY (case_id, revision)

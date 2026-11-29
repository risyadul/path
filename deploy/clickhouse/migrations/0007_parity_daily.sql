-- Daily event counts from a source tool (Mixpanel) next to Path's own counts
-- for the same event names, written by the parity job (server/parity) and read
-- by GET /api/v1/projects/{id}/parity. day is a calendar day in the source
-- project's timezone. The job recomputes recent days on every run; the row
-- with the newest computed_at wins.
CREATE TABLE IF NOT EXISTS path.parity_daily
(
    project_id UUID,
    day Date,
    source LowCardinality(String),
    event String,
    source_count UInt64,
    path_count UInt64,
    diff_ratio Nullable(Float64),
    computed_at DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(computed_at)
PARTITION BY toYYYYMM(day)
ORDER BY (project_id, source, day, event)
-- path:statement
-- Limits for the path_parity user, which inserts into parity_daily and reads
-- events. It cannot be readonly, so the profile caps time and memory only.
CREATE SETTINGS PROFILE IF NOT EXISTS path_parity_limits
SETTINGS max_execution_time = 60 MIN 1 MAX 60,
         max_memory_usage = 536870912 CONST

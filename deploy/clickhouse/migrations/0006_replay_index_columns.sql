-- One row per stored replay chunk (M4). Uploads are idempotent, so a resent
-- chunk inserts the same (project_id, session_id, chunk_index) again;
-- ReplacingMergeTree keeps the newest copy and readers use FINAL.
--
-- person_id is derived at ingest like path.events.person_id (UUIDv5 of the
-- user ID, else of the anonymous ID) and resolved through person_overrides
-- at query time. screen_names lists the screens a chunk shows;
-- frame_screens[i] maps to the record index frame_records[i] of the last
-- frame of that screen in the chunk, for heatmap backgrounds.
-- clock_offset_ms is the shift applied to the device clock when a chunk
-- arrived from the future; started_at and ended_at are already corrected.
-- expires_at is started_at plus the project's retention when the chunk
-- arrived; TTL removes rows after it and the API also hides rows past the
-- project's current retention. Objects are deleted by the API's retention job.
--
-- No chunks were stored before this migration (POST /v1/replay returned
-- 501), so the table is replaced from its current, empty contents. CREATE OR
-- REPLACE is safe to replay.
CREATE OR REPLACE TABLE path.replay_index
(
    project_id UUID,
    session_id UUID,
    chunk_index UInt64,
    object_key String,
    started_at DateTime64(3, 'UTC'),
    ended_at DateTime64(3, 'UTC'),
    received_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC'),
    expires_at DateTime('UTC'),
    clock_offset_ms Int64,
    anonymous_id UUID,
    user_id Nullable(String),
    person_id UUID,
    screen_names Array(String),
    frame_screens Array(String),
    frame_records Array(UInt32),
    record_count UInt32,
    frame_count UInt32,
    secure_frame_count UInt32,
    touch_count UInt32,
    event_count UInt32,
    byte_size UInt32,
    app_version LowCardinality(String),
    app_build LowCardinality(String),
    os_name LowCardinality(String),
    os_version LowCardinality(String),
    device_model LowCardinality(String),
    sdk_name LowCardinality(String),
    sdk_version LowCardinality(String)
)
ENGINE = ReplacingMergeTree(received_at)
PARTITION BY toYYYYMM(started_at)
ORDER BY (project_id, session_id, chunk_index)
TTL expires_at DELETE
AS SELECT
    project_id, session_id, chunk_index, object_key, started_at, ended_at, received_at,
    toDateTime(started_at + INTERVAL 30 DAY, 'UTC') AS expires_at,
    toInt64(0) AS clock_offset_ms,
    toUUID('00000000-0000-0000-0000-000000000000') AS anonymous_id,
    CAST(NULL, 'Nullable(String)') AS user_id,
    toUUID('00000000-0000-0000-0000-000000000000') AS person_id,
    CAST([], 'Array(String)') AS screen_names,
    CAST([], 'Array(String)') AS frame_screens,
    CAST([], 'Array(UInt32)') AS frame_records,
    toUInt32(0) AS record_count, toUInt32(0) AS frame_count, toUInt32(0) AS secure_frame_count,
    toUInt32(0) AS touch_count, toUInt32(0) AS event_count, toUInt32(0) AS byte_size,
    '' AS app_version, '' AS app_build, '' AS os_name, '' AS os_version,
    '' AS device_model, '' AS sdk_name, '' AS sdk_version
FROM path.replay_index;

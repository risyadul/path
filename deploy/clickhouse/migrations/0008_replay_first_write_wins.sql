-- Replay chunks are first-write-wins (M4 review). content_sha256 is the
-- SHA-256 of the decoded chunk (the protobuf inside the gzip object); the
-- collector compares it with a resent chunk (same chunk: accepted, another
-- chunk: 409 chunk_conflict), so compressing a resend again does not matter.
--
-- Partitions now follow the session start encoded in the session_id UUIDv7
-- instead of each chunk's started_at. A resent chunk whose device clock was
-- corrected differently used to land in another month's partition, where
-- ReplacingMergeTree and FINAL could not collapse it with the first copy.
-- Object keys use the same session date.
--
-- The partition key cannot be altered in place, so the table is rebuilt
-- from its current rows; rows written before this migration get an empty
-- content_sha256. CREATE OR REPLACE is safe to replay. Run it while the
-- collector is stopped (docker compose starts the collector only after
-- migrate finishes) so no chunk is indexed during the copy.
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
    sdk_version LowCardinality(String),
    content_sha256 String DEFAULT ''
)
ENGINE = ReplacingMergeTree(received_at)
PARTITION BY toYYYYMM(UUIDv7ToDateTime(session_id))
ORDER BY (project_id, session_id, chunk_index)
TTL expires_at DELETE
AS SELECT
    project_id, session_id, chunk_index, object_key, started_at, ended_at, received_at, expires_at,
    clock_offset_ms, anonymous_id, user_id, person_id, screen_names, frame_screens, frame_records,
    record_count, frame_count, secure_frame_count, touch_count, event_count, byte_size,
    app_version, app_build, os_name, os_version, device_model, sdk_name, sdk_version,
    '' AS content_sha256
FROM path.replay_index;

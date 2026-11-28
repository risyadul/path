CREATE DATABASE IF NOT EXISTS path;

-- path:statement
-- Before enabling writes, set insert_deduplication_token = project_id:batch_id and
-- async_insert_deduplicate = 1 on collector inserts. Keep the same batch ID on retries.
-- Ordinary queries can count duplicates twice until merge. FINAL deduplicates
-- matching sort keys and cannot use the by_person projection. Deduplicate by
-- (project_id, event_id) when repeated events can have different sort keys.
CREATE TABLE IF NOT EXISTS path.events
(
    event_id UUID,
    project_id UUID,
    event LowCardinality(String),
    type LowCardinality(String),
    timestamp DateTime64(3, 'UTC'),
    received_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC'),
    anonymous_id UUID,
    user_id Nullable(String),
    person_id UUID,
    session_id UUID,
    properties String DEFAULT '{}',
    screen_name LowCardinality(String),
    screen_seq Nullable(UInt64),
    previous_screen Nullable(String),
    screen_width Nullable(Float32),
    screen_height Nullable(Float32),
    screen_density Nullable(Float32),
    element_path String,
    element_class LowCardinality(String),
    element_res_id String,
    element_a11y_id String,
    element_text_hash String,
    element_x_norm Nullable(Float32),
    element_y_norm Nullable(Float32),
    network_type LowCardinality(String),
    network_carrier LowCardinality(String),
    network_method LowCardinality(String),
    network_path String,
    network_status Nullable(UInt16),
    network_duration_ms Nullable(Float64),
    app_id LowCardinality(String),
    app_version LowCardinality(String),
    app_build LowCardinality(String),
    os_name LowCardinality(String),
    os_version LowCardinality(String),
    device_id String,
    device_model LowCardinality(String),
    device_manufacturer LowCardinality(String),
    locale LowCardinality(String),
    sdk_name LowCardinality(String),
    sdk_version LowCardinality(String),
    INDEX session_id_bloom session_id TYPE bloom_filter(0.01) GRANULARITY 1,
    PROJECTION by_person
    (
        SELECT project_id, person_id, timestamp, _part_offset
        ORDER BY (project_id, person_id, timestamp)
    )
)
ENGINE = ReplacingMergeTree(received_at)
PARTITION BY toYYYYMM(timestamp)
PRIMARY KEY (project_id, event, toDate(timestamp), person_id, timestamp)
ORDER BY (project_id, event, toDate(timestamp), person_id, timestamp, event_id)
SETTINGS non_replicated_deduplication_window = 1024,
         deduplicate_merge_projection_mode = 'rebuild';

-- path:statement
CREATE TABLE IF NOT EXISTS path.person_distinct_ids
(
    project_id UUID,
    distinct_id_type LowCardinality(String),
    distinct_id String,
    person_id UUID,
    updated_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (project_id, distinct_id_type, distinct_id);

-- path:statement
CREATE TABLE IF NOT EXISTS path.persons
(
    project_id UUID,
    person_id UUID,
    user_id Nullable(String),
    properties String DEFAULT '{}',
    created_at DateTime64(3, 'UTC'),
    updated_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (project_id, person_id);

-- path:statement
-- Identity merges write source-to-canonical mappings here. Queries join the latest
-- override per (project_id, person_id) to existing events without rewriting them.
CREATE TABLE IF NOT EXISTS path.person_overrides
(
    project_id UUID,
    person_id UUID,
    canonical_person_id UUID,
    updated_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (project_id, person_id);

-- path:statement
CREATE TABLE IF NOT EXISTS path.replay_index
(
    project_id UUID,
    session_id UUID,
    chunk_index UInt64,
    object_key String,
    started_at DateTime64(3, 'UTC'),
    ended_at DateTime64(3, 'UTC'),
    received_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC')
)
ENGINE = MergeTree
PARTITION BY toYYYYMM(started_at)
ORDER BY (project_id, session_id, chunk_index);

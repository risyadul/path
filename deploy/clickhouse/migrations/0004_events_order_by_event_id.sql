-- Storage is at-least-once. A retried batch can be stored twice when its
-- insert shares an async flush with other inserts, and clock-skew correction
-- can give the copies different timestamps. The sorting key therefore ends in
-- event_id without timestamp, so ReplacingMergeTree (and FINAL) collapses
-- copies of an event that land on the same UTC day. Analytics queries still
-- deduplicate by (project_id, event_id), because copies on different days or
-- months stay separate.
--
-- CREATE OR REPLACE builds the new table from the current rows and swaps it in
-- atomically, so replaying this statement after it succeeded only rebuilds the
-- same table. Stop the collector before upgrading an existing stack: rows
-- inserted during the copy are not carried over, and Compose starts the
-- migrator before it replaces a running collector. Grants are on path.* and
-- survive the swap.
CREATE OR REPLACE TABLE path.events
(
    event_id UUID,
    project_id UUID,
    event LowCardinality(String),
    type LowCardinality(String),
    timestamp DateTime64(3, 'UTC'),
    client_timestamp DateTime64(3, 'UTC'),
    received_at DateTime64(3, 'UTC') DEFAULT now64(3, 'UTC'),
    anonymous_id UUID,
    user_id Nullable(String),
    previous_id Nullable(String),
    person_id UUID,
    session_id UUID,
    properties String DEFAULT '{}',
    screen_name LowCardinality(String),
    screen_seq Nullable(UInt64),
    previous_screen Nullable(String),
    screen_width Nullable(Float32),
    screen_height Nullable(Float32),
    screen_density Nullable(Float32),
    element_selector String,
    element_path_id Nullable(String),
    element_interaction LowCardinality(String),
    element_nodes String,
    element_x_dp Nullable(Float32),
    element_y_dp Nullable(Float32),
    element_bounds_x Nullable(Float32),
    element_bounds_y Nullable(Float32),
    element_bounds_w Nullable(Float32),
    element_bounds_h Nullable(Float32),
    element_target_class LowCardinality(String),
    element_target_res_id Nullable(String),
    element_target_text Nullable(String),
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
PRIMARY KEY (project_id, event, toDate(timestamp), person_id)
ORDER BY (project_id, event, toDate(timestamp), person_id, event_id)
SETTINGS non_replicated_deduplication_window = 1024,
         deduplicate_merge_projection_mode = 'rebuild'
AS SELECT
    event_id, project_id, event, type, timestamp, client_timestamp, received_at,
    anonymous_id, user_id, previous_id, person_id, session_id, properties,
    screen_name, screen_seq, previous_screen, screen_width, screen_height, screen_density,
    element_selector, element_path_id, element_interaction, element_nodes,
    element_x_dp, element_y_dp, element_bounds_x, element_bounds_y, element_bounds_w, element_bounds_h,
    element_target_class, element_target_res_id, element_target_text,
    network_type, network_carrier, network_method, network_path, network_status, network_duration_ms,
    app_id, app_version, app_build, os_name, os_version,
    device_id, device_model, device_manufacturer, locale, sdk_name, sdk_version
FROM path.events;

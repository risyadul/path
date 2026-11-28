-- Align path.events with the v1 event and element schemas. No rows exist before
-- this migration, so the M0 element columns are dropped rather than migrated.
-- Every action is guarded so a partially applied migration can be replayed.
ALTER TABLE path.events
    DROP COLUMN IF EXISTS element_path,
    DROP COLUMN IF EXISTS element_class,
    DROP COLUMN IF EXISTS element_res_id,
    DROP COLUMN IF EXISTS element_a11y_id,
    DROP COLUMN IF EXISTS element_text_hash,
    DROP COLUMN IF EXISTS element_x_norm,
    DROP COLUMN IF EXISTS element_y_norm;

-- path:statement
-- client_timestamp keeps the device time; timestamp holds the skew-corrected time.
ALTER TABLE path.events
    ADD COLUMN IF NOT EXISTS client_timestamp DateTime64(3, 'UTC') AFTER timestamp,
    ADD COLUMN IF NOT EXISTS previous_id Nullable(String) AFTER user_id;

-- path:statement
-- element_nodes is the JSON array of nodes, target first. The element_target_*
-- columns copy nodes[0] for heatmaps and defined events.
ALTER TABLE path.events
    ADD COLUMN IF NOT EXISTS element_selector String AFTER screen_density,
    ADD COLUMN IF NOT EXISTS element_path_id Nullable(String) AFTER element_selector,
    ADD COLUMN IF NOT EXISTS element_interaction LowCardinality(String) AFTER element_path_id,
    ADD COLUMN IF NOT EXISTS element_nodes String AFTER element_interaction,
    ADD COLUMN IF NOT EXISTS element_x_dp Nullable(Float32) AFTER element_nodes,
    ADD COLUMN IF NOT EXISTS element_y_dp Nullable(Float32) AFTER element_x_dp,
    ADD COLUMN IF NOT EXISTS element_bounds_x Nullable(Float32) AFTER element_y_dp,
    ADD COLUMN IF NOT EXISTS element_bounds_y Nullable(Float32) AFTER element_bounds_x,
    ADD COLUMN IF NOT EXISTS element_bounds_w Nullable(Float32) AFTER element_bounds_y,
    ADD COLUMN IF NOT EXISTS element_bounds_h Nullable(Float32) AFTER element_bounds_w,
    ADD COLUMN IF NOT EXISTS element_target_class LowCardinality(String) AFTER element_bounds_h,
    ADD COLUMN IF NOT EXISTS element_target_res_id Nullable(String) AFTER element_target_class,
    ADD COLUMN IF NOT EXISTS element_target_text Nullable(String) AFTER element_target_res_id;

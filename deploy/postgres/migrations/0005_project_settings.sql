-- Per-project remote configuration and replay settings (M4). The collector
-- serves them from /v1/config and enforces replay_enabled, kill_switch and
-- sample_rate on POST /v1/replay. A project without a row uses the defaults
-- below: replay off, nothing blocked, 30-day replay retention.
CREATE TABLE project_settings (
    project_id uuid PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    replay_enabled boolean NOT NULL DEFAULT false,
    sample_rate double precision NOT NULL DEFAULT 0 CHECK (sample_rate >= 0 AND sample_rate <= 1),
    max_fps smallint NOT NULL DEFAULT 1 CHECK (max_fps BETWEEN 1 AND 5),
    quality_wifi text NOT NULL DEFAULT 'medium' CHECK (quality_wifi IN ('low', 'medium', 'high')),
    quality_cellular text NOT NULL DEFAULT 'low' CHECK (quality_cellular IN ('low', 'medium', 'high')),
    cellular_allowed boolean NOT NULL DEFAULT false,
    -- Validated by the API against spec/schema/v1/config-response.json.
    masking_rules jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(masking_rules) = 'array' AND jsonb_array_length(masking_rules) <= 200),
    blocked_app_versions text[] NOT NULL DEFAULT '{}' CHECK (cardinality(blocked_app_versions) <= 500),
    kill_switch boolean NOT NULL DEFAULT false,
    retention_days integer NOT NULL DEFAULT 30 CHECK (retention_days BETWEEN 1 AND 365),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid REFERENCES users(id) ON DELETE SET NULL
);

CREATE TRIGGER project_settings_updated_at
    BEFORE UPDATE ON project_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

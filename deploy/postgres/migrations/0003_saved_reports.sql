-- Saved reports (M2). kind selects the query shape; definition holds the
-- dashboard's query JSON. No rows exist before this migration because the
-- API had no report endpoints.
ALTER TABLE saved_reports
    ADD COLUMN kind text NOT NULL DEFAULT 'insights'
        CHECK (kind IN ('insights', 'funnels', 'retention')),
    ADD COLUMN created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    ADD CONSTRAINT saved_reports_name_length CHECK (char_length(name) BETWEEN 1 AND 200);

ALTER TABLE saved_reports ALTER COLUMN kind DROP DEFAULT;

DROP INDEX saved_reports_project_id_idx;
CREATE INDEX saved_reports_project_updated_idx ON saved_reports (project_id, updated_at DESC);

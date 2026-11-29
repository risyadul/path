-- Replay records at up to five frames per second by default (owner decision,
-- 2026-11-30). Only the column default changes: projects that already saved
-- their settings keep the rate they chose.
ALTER TABLE project_settings ALTER COLUMN max_fps SET DEFAULT 5;

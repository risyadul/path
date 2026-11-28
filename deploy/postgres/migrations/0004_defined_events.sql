-- Defined events (M3): saved rules over autocapture and screen data, resolved
-- at query time. The table exists since 0001; no rows exist before this
-- migration because the API had no defined-event endpoints.
ALTER TABLE defined_events
    ADD COLUMN description text NOT NULL DEFAULT '',
    ADD COLUMN created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    ADD CONSTRAINT defined_events_name_length CHECK (char_length(name) BETWEEN 1 AND 200),
    ADD CONSTRAINT defined_events_description_length CHECK (char_length(description) <= 1000),
    -- The API validates the rule; the database only insists on a versioned object.
    ADD CONSTRAINT defined_events_rule_object CHECK (jsonb_typeof(rule) = 'object' AND rule ? 'version');

-- Names are unique per project regardless of case ("Pickup tapped" and
-- "pickup tapped" would be indistinguishable in pickers).
CREATE UNIQUE INDEX defined_events_project_lower_name_idx ON defined_events (project_id, lower(name));

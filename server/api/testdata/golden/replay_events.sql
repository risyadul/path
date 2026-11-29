SELECT toString(event_id) AS event_id, event, type,
	toUnixTimestamp64Milli(timestamp) AS ts_ms, screen_name,
	toBool(JSONExtractString(properties, '$rage_tap') = 'true') AS rage,
	toBool(JSONExtractString(properties, '$dead_tap') = 'true') AS dead
FROM path.events
WHERE project_id = {project_id:UUID} AND session_id = {session_id:UUID}
	AND timestamp >= {p0:DateTime64(3, 'UTC')}
	AND timestamp <= {p1:DateTime64(3, 'UTC')}
ORDER BY timestamp, event_id
LIMIT 1 BY event_id
LIMIT 2001
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-10-30 12:00:00.000",
  "p1": "2026-10-30 13:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "session_id": "019bc460-d001-7000-8000-000000000001"
}

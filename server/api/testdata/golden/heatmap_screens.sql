SELECT screen_name, count() AS taps, countIf(JSONExtractString(properties, '$rage_tap') = 'true') AS rage_taps, countIf(JSONExtractString(properties, '$dead_tap') = 'true') AS dead_taps
FROM path.events FINAL
WHERE project_id = {project_id:UUID} AND event = {tap_event:String}
	AND timestamp >= {p0:DateTime64(3, 'UTC')}
	AND timestamp < {p1:DateTime64(3, 'UTC')}
	AND screen_name != ''
GROUP BY screen_name
ORDER BY taps DESC, screen_name ASC
LIMIT 200
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-11-01 00:00:00.000",
  "p1": "2026-11-29 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "tap_event": "$tap"
}

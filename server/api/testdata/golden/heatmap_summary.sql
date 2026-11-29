SELECT count() AS taps, countIf(JSONExtractString(properties, '$rage_tap') = 'true') AS rage_taps, countIf(JSONExtractString(properties, '$dead_tap') = 'true') AS dead_taps,
	uniqExact(person_id) AS persons,
	topKIf(1)((screen_width, screen_height), isNotNull(screen_width) AND isNotNull(screen_height)) AS viewports
FROM path.events FINAL
WHERE project_id = {project_id:UUID} AND event = {tap_event:String}
	AND timestamp >= {p0:DateTime64(3, 'UTC')}
	AND timestamp < {p1:DateTime64(3, 'UTC')}
	AND screen_name = {screen:String}
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-11-01 00:00:00.000",
  "p1": "2026-11-29 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "screen": "x' OR 1=1 --\\",
  "tap_event": "$tap"
}

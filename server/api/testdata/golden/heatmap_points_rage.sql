SELECT (floor((element_bounds_x + element_x_dp) / 4) + 0.5) * 4 AS x,
	(floor((element_bounds_y + element_y_dp) / 4) + 0.5) * 4 AS y, count() AS hits
FROM path.events FINAL
WHERE project_id = {project_id:UUID} AND event = {tap_event:String}
	AND timestamp >= {p0:DateTime64(3, 'UTC')}
	AND timestamp < {p1:DateTime64(3, 'UTC')}
	AND screen_name = {screen:String}
	AND isNotNull(element_bounds_x) AND isNotNull(element_bounds_y) AND isNotNull(element_x_dp) AND isNotNull(element_y_dp)
	AND JSONExtractString(properties, '$rage_tap') = 'true'
GROUP BY x, y
ORDER BY hits DESC, x ASC, y ASC
LIMIT 5000
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-11-01 00:00:00.000",
  "p1": "2026-11-29 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "screen": "x' OR 1=1 --\\",
  "tap_event": "$tap"
}

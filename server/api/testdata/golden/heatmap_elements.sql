SELECT element_selector AS selector, element_path_id AS path_id,
	any(element_target_class) AS target_class, anyIf(element_target_text, isNotNull(element_target_text)) AS target_text,
	count() AS taps, countIf(JSONExtractString(properties, '$rage_tap') = 'true') AS rage_taps, countIf(JSONExtractString(properties, '$dead_tap') = 'true') AS dead_taps,
	uniqExact(person_id) AS persons,
	countIf(isNotNull(element_bounds_w)) AS bounded,
	medianIf(element_bounds_x, isNotNull(element_bounds_x)) AS bounds_x, medianIf(element_bounds_y, isNotNull(element_bounds_y)) AS bounds_y,
	medianIf(element_bounds_w, isNotNull(element_bounds_w)) AS bounds_w, medianIf(element_bounds_h, isNotNull(element_bounds_h)) AS bounds_h
FROM path.events FINAL
WHERE project_id = {project_id:UUID} AND event = {tap_event:String}
	AND timestamp >= {p0:DateTime64(3, 'UTC')}
	AND timestamp < {p1:DateTime64(3, 'UTC')}
	AND screen_name = {screen:String}
GROUP BY selector, path_id
ORDER BY taps DESC, selector ASC
LIMIT 50
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-11-01 00:00:00.000",
  "p1": "2026-11-29 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "screen": "x' OR 1=1 --\\",
  "tap_event": "$tap"
}

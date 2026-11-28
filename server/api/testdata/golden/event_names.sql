SELECT event, argMax(type, timestamp) AS event_type,
	uniqIf(event_id, timestamp >= now64(3) - INTERVAL 30 DAY) AS count_30d,
	toUnixTimestamp64Milli(max(timestamp)) AS last_seen_ms
FROM path.events
WHERE project_id = {project_id:UUID}
  AND timestamp >= now64(3) - INTERVAL 90 DAY
  AND positionCaseInsensitiveUTF8(event, {p0:String}) > 0
GROUP BY event
ORDER BY count_30d DESC, event ASC
LIMIT {p1:UInt16}
FORMAT JSONEachRow

-- params:
{
  "p0": "x' OR 1=1 --\\",
  "p1": "25",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

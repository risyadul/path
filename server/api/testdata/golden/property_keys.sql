SELECT key
FROM (SELECT arrayJoin(JSONExtractKeys(properties)) AS key
	FROM (SELECT properties FROM path.events
		WHERE project_id = {project_id:UUID} AND timestamp >= now64(3) - INTERVAL 30 DAY AND event = {p0:String}
		ORDER BY received_at DESC
		LIMIT 10000))
GROUP BY key
ORDER BY count() DESC, key ASC
LIMIT 500
FORMAT JSONEachRow

-- params:
{
  "p0": "x' OR 1=1 --\\",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

SELECT bd_set, bd_val
FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.bd_set AS bd_set, d.bd_val AS bd_val
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, toUInt8(JSONHas(properties, {p5:String})) AS bd_set, JSONExtractString(properties, {p6:String}) AS bd_val
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p7:DateTime64(3, 'UTC')}
			AND timestamp < {p8:DateTime64(3, 'UTC')}
			AND event = {p0:String}
			AND (positionCaseInsensitiveUTF8(os_name, {p1:String}) > 0) AND (NOT JSONHas(properties, {p2:String}))
			AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id)
GROUP BY bd_set, bd_val
ORDER BY count() DESC, bd_set DESC, bd_val ASC
LIMIT 10
FORMAT JSONEachRow

-- params:
{
  "p0": "Order Created",
  "p1": "x' OR 1=1 --\\",
  "p2": "plan",
  "p3": "x' OR 1=1 --\\",
  "p4": "x' OR 1=1 --\\",
  "p5": "plan",
  "p6": "plan",
  "p7": "2026-11-04 00:00:00.000",
  "p8": "2026-11-18 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

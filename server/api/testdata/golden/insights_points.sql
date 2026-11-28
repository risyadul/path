SELECT bd, bucket, count() / uniqExact(pid) AS value
FROM (SELECT if(bd_raw IN (SELECT bd_raw FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.bd_raw AS bd_raw
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, JSONExtractString(properties, {p5:String}) AS bd_raw
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p6:DateTime64(3, 'UTC')}
			AND timestamp < {p7:DateTime64(3, 'UTC')}
			AND event = {p0:String}
			AND (positionCaseInsensitiveUTF8(os_name, {p1:String}) > 0) AND (NOT JSONHas(properties, {p2:String}))
			AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id) GROUP BY bd_raw ORDER BY count() DESC, bd_raw ASC LIMIT 10), bd_raw, '$other') AS bd, toDateTime(toMonday(ts), 'UTC') AS bucket, pid
	FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.bd_raw AS bd_raw
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, JSONExtractString(properties, {p5:String}) AS bd_raw
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p6:DateTime64(3, 'UTC')}
			AND timestamp < {p7:DateTime64(3, 'UTC')}
			AND event = {p0:String}
			AND (positionCaseInsensitiveUTF8(os_name, {p1:String}) > 0) AND (NOT JSONHas(properties, {p2:String}))
			AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id))
GROUP BY bd, bucket
ORDER BY bd ASC, bucket ASC WITH FILL FROM toDateTime({fill_from:String}, 'UTC') TO toDateTime({fill_to:String}, 'UTC') STEP INTERVAL 1 WEEK
FORMAT JSONEachRow

-- params:
{
  "fill_from": "2026-11-02 00:00:00",
  "fill_to": "2026-11-18 00:00:00",
  "p0": "Order Created",
  "p1": "x' OR 1=1 --\\",
  "p2": "plan",
  "p3": "x' OR 1=1 --\\",
  "p4": "x' OR 1=1 --\\",
  "p5": "plan",
  "p6": "2026-11-04 00:00:00.000",
  "p7": "2026-11-18 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

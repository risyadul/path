SELECT k_set, k_val, k_other, bucket, toFloat64(uniqExact(pid)) AS value
FROM (SELECT toUInt8(0) AS k_other, toUInt8(0) AS k_set, '' AS k_val, toDateTime(toStartOfHour(ts), 'UTC') AS bucket, pid
	FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid
	FROM (SELECT timestamp AS ts, person_id AS raw_pid
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p1:DateTime64(3, 'UTC')}
			AND timestamp < {p2:DateTime64(3, 'UTC')}
			AND event = {p0:String}) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id))
GROUP BY k_set, k_val, k_other, bucket
ORDER BY k_set ASC, k_val ASC, k_other ASC, bucket ASC WITH FILL FROM toDateTime({fill_from:String}, 'UTC') TO toDateTime({fill_to:String}, 'UTC') STEP INTERVAL 1 HOUR
FORMAT JSONEachRow

-- params:
{
  "fill_from": "2026-11-01 00:00:00",
  "fill_to": "2026-11-02 00:00:00",
  "p0": "App Opened",
  "p1": "2026-11-01 00:00:00.000",
  "p2": "2026-11-02 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

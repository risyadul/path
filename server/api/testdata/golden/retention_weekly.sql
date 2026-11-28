SELECT toString(s.cohort) AS cohort_start, count() AS size,
	sumForEach(arrayMap(k -> toUInt64(has(r.buckets, addWeeks(s.cohort, k))), range({periods:UInt8}))) AS vals
FROM (SELECT pid, toMonday(min(ts)) AS cohort
	FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid
	FROM (SELECT timestamp AS ts, person_id AS raw_pid
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p5:DateTime64(3, 'UTC')}
			AND timestamp < {p6:DateTime64(3, 'UTC')}
			AND event = {p4:String}
			AND (JSONExtractString(properties, {p0:String}) = {p1:String}) AND (positionCaseInsensitiveUTF8(os_name, {p2:String}) > 0) AND (NOT JSONHas(properties, {p3:String}))) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id)
	GROUP BY pid) AS s
LEFT JOIN (SELECT pid, groupUniqArray(toMonday(ts)) AS buckets
	FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid
	FROM (SELECT timestamp AS ts, person_id AS raw_pid
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p8:DateTime64(3, 'UTC')}
			AND timestamp < {p9:DateTime64(3, 'UTC')}
			AND event = {p7:String}
			AND (JSONExtractString(properties, {p0:String}) = {p1:String}) AND (positionCaseInsensitiveUTF8(os_name, {p2:String}) > 0) AND (NOT JSONHas(properties, {p3:String}))) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id)
	GROUP BY pid) AS r ON s.pid = r.pid
GROUP BY s.cohort
ORDER BY s.cohort ASC
FORMAT JSONEachRow

-- params:
{
  "p0": "x' OR 1=1 --\\",
  "p1": "x' OR 1=1 --\\",
  "p2": "x' OR 1=1 --\\",
  "p3": "plan",
  "p4": "Signed Up",
  "p5": "2026-11-04 00:00:00.000",
  "p6": "2026-11-11 00:00:00.000",
  "p7": "Order Created",
  "p8": "2026-11-02 00:00:00.000",
  "p9": "2026-11-30 00:00:00.000",
  "periods": "3",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

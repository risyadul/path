SELECT toString(s.cohort) AS cohort_start, count() AS size,
	sumForEach(arrayMap(k -> toUInt64(has(r.buckets, addDays(s.cohort, k))), range({periods:UInt8}))) AS vals
FROM (SELECT pid, toDate(min(ts)) AS cohort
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
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id)
	GROUP BY pid) AS s
LEFT JOIN (SELECT pid, groupUniqArray(toDate(ts)) AS buckets
	FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid
	FROM (SELECT timestamp AS ts, person_id AS raw_pid
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p6:DateTime64(3, 'UTC')}
			AND timestamp < {p7:DateTime64(3, 'UTC')}
			AND ((event = {p3:String}) AND (screen_name = {p4:String}) AND (match(element_selector, {p5:String})))) AS d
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
  "p0": "App Opened",
  "p1": "2026-11-02 00:00:00.000",
  "p2": "2026-11-09 00:00:00.000",
  "p3": "$tap",
  "p4": "Home",
  "p5": "\u003eCardView(?::eq[(][0-9]+[)])?#cvPickup$",
  "p6": "2026-11-02 00:00:00.000",
  "p7": "2026-11-10 00:00:00.000",
  "periods": "2",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

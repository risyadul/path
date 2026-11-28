SELECT toString(pid) AS person_id, argMaxIf(uid, ts, isNotNull(uid)) AS user_id_latest,
	toUnixTimestamp64Milli(min(ts)) AS first_seen_ms, toUnixTimestamp64Milli(max(ts)) AS last_seen_ms,
	count() AS event_count
FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.uid AS uid, d.anon AS anon
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, user_id AS uid, anonymous_id AS anon
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p0:DateTime64(3, 'UTC')}
			AND timestamp < {p1:DateTime64(3, 'UTC')}) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id)
GROUP BY pid
HAVING 1
  AND countIf(startsWith(ifNull(uid, ''), {search:String}) OR anon = toUUIDOrZero({search:String})) > 0
  AND (max(ts), pid) < (fromUnixTimestamp64Milli({p2:Int64}, 'UTC'), {p3:UUID})
ORDER BY max(ts) DESC, pid DESC
LIMIT {p4:UInt16}
FORMAT JSONEachRow

-- params:
{
  "p0": "2000-01-01 00:00:00.000",
  "p1": "2100-01-01 00:00:00.000",
  "p2": "1795000000000",
  "p3": "019bc460-0000-7000-8000-0000000000aa",
  "p4": "51",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "search": "x' OR 1=1 --\\"
}

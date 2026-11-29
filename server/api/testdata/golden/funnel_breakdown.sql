SELECT k_set, k_val, k_other, [countIf(level >= 1), countIf(level >= 2), countIf(level >= 3)] AS counts,
	[NULL, if(countIf(level >= 2) = 0, NULL, quantileExactInclusiveIf(0.5)(toFloat64(chain[2] - chain[1]) / 1000, level >= 2)), if(countIf(level >= 3) = 0, NULL, quantileExactInclusiveIf(0.5)(toFloat64(chain[3] - chain[2]) / 1000, level >= 3))] AS medians
FROM (SELECT toUInt8(bd_first NOT IN (SELECT bd_first FROM (SELECT pid, argMinIf((bd_set, bd_val), ms, c1 = 1) AS bd_first,
		arraySort(groupArrayIf((ms, arrayMin(step_list), step_list), notEmpty(step_list))) AS rows
	FROM (SELECT pid, toUInt64(toUnixTimestamp64Milli(ts)) AS ms, c1, arrayFilter(s -> s > 0, [if(c3 = 1, 3, 0), if(c2 = 1, 2, 0), if(c1 = 1, 1, 0)]) AS step_list, bd_set, bd_val FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.c1 AS c1, d.c2 AS c2, d.c3 AS c3, d.bd_set AS bd_set, d.bd_val AS bd_val
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, toUInt8(event = {p1:String} AND timestamp < {p0:DateTime64(3, 'UTC')}) AS c1, toUInt8(event = {p2:String} AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS c2, toUInt8(event = {p5:String}) AS c3, toUInt8(app_version != '') AS bd_set, app_version AS bd_val
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p7:DateTime64(3, 'UTC')}
			AND timestamp < {p8:DateTime64(3, 'UTC')}
			AND (event = {p1:String} OR event = {p2:String} OR event = {p5:String})
			AND (positionCaseInsensitiveUTF8(os_name, {p6:String}) > 0)) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id))
	GROUP BY pid
	HAVING max(c1) = 1) GROUP BY bd_first ORDER BY count() DESC, bd_first.1 DESC, bd_first.2 ASC LIMIT 10)) AS k_other, if(k_other = 1, 0, bd_first.1) AS k_set, if(k_other = 1, '', bd_first.2) AS k_val, level, chains[level] AS chain
	FROM (SELECT bd_first, chains, arrayCount(c -> notEmpty(c), chains) AS level
		FROM (SELECT bd_first, arrayFold((acc, r) -> if(notEmpty(acc[3]), acc,
		arrayFold((a, s) -> if(s = 1, arrayMap((slot, i) -> if(i = 1, [r.1], slot), a, arrayEnumerate(a)),
			if(notEmpty(a[s - 1]) AND r.1 <= a[s - 1][1] + {window_ms:UInt64},
				arrayMap((slot, i) -> if(i = s, arrayPushBack(a[s - 1], r.1), slot), a, arrayEnumerate(a)),
				a)),
			r.3, acc)),
		rows, arrayResize([emptyArrayUInt64()], 3)) AS chains
			FROM (SELECT pid, argMinIf((bd_set, bd_val), ms, c1 = 1) AS bd_first,
		arraySort(groupArrayIf((ms, arrayMin(step_list), step_list), notEmpty(step_list))) AS rows
	FROM (SELECT pid, toUInt64(toUnixTimestamp64Milli(ts)) AS ms, c1, arrayFilter(s -> s > 0, [if(c3 = 1, 3, 0), if(c2 = 1, 2, 0), if(c1 = 1, 1, 0)]) AS step_list, bd_set, bd_val FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.c1 AS c1, d.c2 AS c2, d.c3 AS c3, d.bd_set AS bd_set, d.bd_val AS bd_val
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, toUInt8(event = {p1:String} AND timestamp < {p0:DateTime64(3, 'UTC')}) AS c1, toUInt8(event = {p2:String} AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS c2, toUInt8(event = {p5:String}) AS c3, toUInt8(app_version != '') AS bd_set, app_version AS bd_val
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p7:DateTime64(3, 'UTC')}
			AND timestamp < {p8:DateTime64(3, 'UTC')}
			AND (event = {p1:String} OR event = {p2:String} OR event = {p5:String})
			AND (positionCaseInsensitiveUTF8(os_name, {p6:String}) > 0)) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id))
	GROUP BY pid
	HAVING max(c1) = 1))))
GROUP BY k_set, k_val, k_other
ORDER BY k_other ASC, counts[1] DESC, k_set DESC, k_val ASC
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-11-16 00:00:00.000",
  "p1": "App Opened",
  "p2": "Product Viewed",
  "p3": "x' OR 1=1 --\\",
  "p4": "x' OR 1=1 --\\",
  "p5": "Order Created",
  "p6": "x' OR 1=1 --\\",
  "p7": "2026-11-02 00:00:00.000",
  "p8": "2026-11-16 01:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "window_ms": "3600000"
}

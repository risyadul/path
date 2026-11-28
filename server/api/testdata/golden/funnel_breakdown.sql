SELECT bd, [countIf(level >= 1), countIf(level >= 2), countIf(level >= 3)] AS counts,
	[NULL, if(countIf(level >= 2) = 0, NULL, quantileExactInclusiveIf(0.5)(toFloat64(chain[2] - chain[1]) / 1000, level >= 2)), if(countIf(level >= 3) = 0, NULL, quantileExactInclusiveIf(0.5)(toFloat64(chain[3] - chain[2]) / 1000, level >= 3))] AS medians
FROM (SELECT if(bd_first IN (SELECT bd_first FROM (SELECT pid, argMinIf(bd_raw, ms, c1 = 1) AS bd_first,
		windowFunnel({window_ms:UInt64})(ms, c1 = 1, c2 = 1, c3 = 1) AS level,
		arraySort(arrayFlatten(groupArray(arrayMap(s -> (ms, s), arrayFilter(s -> s > 0, [if(c1 = 1, 1, 0), if(c2 = 1, 2, 0), if(c3 = 1, 3, 0)]))))) AS step_events
	FROM (SELECT pid, toUInt64(toUnixTimestamp64Milli(ts)) AS ms, c1, c2, c3, bd_raw FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.c1 AS c1, d.c2 AS c2, d.c3 AS c3, d.bd_raw AS bd_raw
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, toUInt8(event = {p1:String} AND timestamp < {p0:DateTime64(3, 'UTC')}) AS c1, toUInt8(event = {p2:String} AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS c2, toUInt8(event = {p5:String}) AS c3, app_version AS bd_raw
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
	HAVING level > 0) GROUP BY bd_first ORDER BY count() DESC, bd_first ASC LIMIT 10), bd_first, '$other') AS bd, level, arrayFold((acc, e) -> if(length(acc[3]) > 0, acc,
		if(e.2 = 1, arrayMap((slot, i) -> if(i = 1, [e.1], slot), acc, arrayEnumerate(acc)),
		if(length(acc[e.2 - 1]) > 0 AND e.1 <= acc[e.2 - 1][1] + {window_ms:UInt64},
			arrayMap((slot, i) -> if(i = e.2, arrayPushBack(acc[e.2 - 1], e.1), slot), acc, arrayEnumerate(acc)),
			acc))),
		step_events, arrayResize([emptyArrayUInt64()], 3))[level] AS chain
	FROM (SELECT pid, argMinIf(bd_raw, ms, c1 = 1) AS bd_first,
		windowFunnel({window_ms:UInt64})(ms, c1 = 1, c2 = 1, c3 = 1) AS level,
		arraySort(arrayFlatten(groupArray(arrayMap(s -> (ms, s), arrayFilter(s -> s > 0, [if(c1 = 1, 1, 0), if(c2 = 1, 2, 0), if(c3 = 1, 3, 0)]))))) AS step_events
	FROM (SELECT pid, toUInt64(toUnixTimestamp64Milli(ts)) AS ms, c1, c2, c3, bd_raw FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid, d.c1 AS c1, d.c2 AS c2, d.c3 AS c3, d.bd_raw AS bd_raw
	FROM (SELECT timestamp AS ts, person_id AS raw_pid, toUInt8(event = {p1:String} AND timestamp < {p0:DateTime64(3, 'UTC')}) AS c1, toUInt8(event = {p2:String} AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS c2, toUInt8(event = {p5:String}) AS c3, app_version AS bd_raw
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
	HAVING level > 0))
GROUP BY bd
ORDER BY counts[1] DESC, bd ASC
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

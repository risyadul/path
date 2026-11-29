SELECT k_set, k_val, k_other, toFloat64(count()) AS value, count() AS events
FROM (SELECT toUInt8(0) AS k_other, toUInt8(0) AS k_set, '' AS k_val, pid
	FROM (SELECT d.ts AS ts, if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), d.raw_pid, o.canonical) AS pid
	FROM (SELECT timestamp AS ts, person_id AS raw_pid
		FROM path.events FINAL
		WHERE project_id = {project_id:UUID}
			AND timestamp >= {p5:DateTime64(3, 'UTC')}
			AND timestamp < {p6:DateTime64(3, 'UTC')}
			AND ((event = {p0:String}) AND (screen_name = {p1:String}) AND (match(element_selector, {p2:String})))
			AND (JSONExtractString(properties, {p3:String}) = {p4:String})) AS d
	LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON d.raw_pid = o.person_id))
GROUP BY k_set, k_val, k_other
FORMAT JSONEachRow

-- params:
{
  "fill_from": "2026-11-02 00:00:00",
  "fill_to": "2026-11-16 00:00:00",
  "p0": "$tap",
  "p1": "Home",
  "p2": "\u003eCardView(?::eq[(][0-9]+[)])?#cvPickup$",
  "p3": "x' OR 1=1 --\\",
  "p4": "x' OR 1=1 --\\",
  "p5": "2026-11-02 00:00:00.000",
  "p6": "2026-11-16 00:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

SELECT * FROM (SELECT toString(r.session_id) AS session_id,
	toUnixTimestamp64Milli(r.started) AS started_ms, toUnixTimestamp64Milli(r.ended) AS ended_ms,
	toString(if(o.canonical = toUUID('00000000-0000-0000-0000-000000000000'), r.raw_pid, o.canonical)) AS person_id,
	r.s_user_id AS user_id, toString(r.s_anonymous_id) AS anonymous_id, r.s_chunk_count AS chunk_count,
	r.s_screens AS screens, r.s_frame_count AS frame_count, r.s_secure_frame_count AS secure_frame_count,
	r.s_touch_count AS touch_count, r.s_event_count AS event_count, r.s_byte_size AS byte_size,
	r.s_app_version AS app_version, r.s_os_name AS os_name, r.s_os_version AS os_version,
	r.s_device_model AS device_model, r.s_sdk_name AS sdk_name, r.s_sdk_version AS sdk_version
FROM (SELECT session_id,
		min(started_at) AS started, max(ended_at) AS ended,
		argMax(person_id, chunk_index) AS raw_pid,
		argMaxIf(user_id, chunk_index, isNotNull(user_id)) AS s_user_id,
		argMin(anonymous_id, chunk_index) AS s_anonymous_id,
		count() AS s_chunk_count,
		arraySlice(arrayDistinct(arrayFlatten(arrayMap(x -> x.2, arraySort(x -> x.1,
			groupArray((chunk_index, screen_names)))))), 1, 50) AS s_screens,
		sum(frame_count) AS s_frame_count, sum(secure_frame_count) AS s_secure_frame_count,
		sum(touch_count) AS s_touch_count, sum(event_count) AS s_event_count, sum(byte_size) AS s_byte_size,
		argMax(app_version, chunk_index) AS s_app_version, argMax(os_name, chunk_index) AS s_os_name,
		argMax(os_version, chunk_index) AS s_os_version, argMax(device_model, chunk_index) AS s_device_model,
		argMax(sdk_name, chunk_index) AS s_sdk_name, argMax(sdk_version, chunk_index) AS s_sdk_version
	FROM path.replay_index FINAL
	WHERE project_id = {project_id:UUID}
		AND started_at >= {p6:DateTime64(3, 'UTC')}
		AND started_at < {p7:DateTime64(3, 'UTC')}
	GROUP BY session_id
	HAVING started >= {p0:DateTime64(3, 'UTC')} AND started < {p1:DateTime64(3, 'UTC')} AND has(groupUniqArrayArray(screen_names), {p2:String})
		AND (started, session_id) < (fromUnixTimestamp64Milli({p3:Int64}, 'UTC'), {p4:UUID})
) AS r
LEFT JOIN (SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id) AS o ON r.raw_pid = o.person_id)
WHERE person_id = {p5:UUID}
ORDER BY started_ms DESC, session_id DESC
LIMIT {p8:UInt16}
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-11-01 00:00:00.000",
  "p1": "2026-11-29 00:00:00.000",
  "p2": "x' OR 1=1 --\\",
  "p3": "1764374400000",
  "p4": "019bc460-d001-7000-8000-000000000001",
  "p5": "55555555-5555-4555-8555-555555555555",
  "p6": "2026-10-31 00:00:00.000",
  "p7": "2026-11-30 00:00:00.000",
  "p8": "21",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

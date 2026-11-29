SELECT toString(session_id) AS session_id, chunk_index,
	frame_records[indexOf(frame_screens, {screen:String})] AS record_index,
	toUnixTimestamp64Milli(started_at) AS started_ms
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND has(frame_screens, {screen:String})
	AND started_at >= {p0:DateTime64(3, 'UTC')}
ORDER BY started_at DESC, session_id DESC, chunk_index DESC
LIMIT 1
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-10-30 12:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "screen": "x' OR 1=1 --\\"
}

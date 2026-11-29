SELECT chunk_index, toUnixTimestamp64Milli(started_at) AS started_ms,
	toUnixTimestamp64Milli(ended_at) AS ended_ms, byte_size
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND session_id = {session_id:UUID}
	AND started_at >= {p0:DateTime64(3, 'UTC')}
ORDER BY chunk_index
LIMIT 5000
FORMAT JSONEachRow

-- params:
{
  "p0": "2026-10-30 12:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "session_id": "019bc460-d001-7000-8000-000000000001"
}

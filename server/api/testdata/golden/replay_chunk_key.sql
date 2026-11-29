SELECT object_key
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND session_id = {session_id:UUID}
	AND chunk_index = {p0:UInt64}
	AND started_at >= {p1:DateTime64(3, 'UTC')}
LIMIT 1
FORMAT JSONEachRow

-- params:
{
  "p0": "7",
  "p1": "2026-10-30 12:00:00.000",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "session_id": "019bc460-d001-7000-8000-000000000001"
}

SELECT event_id, event, type, toUnixTimestamp64Milli(timestamp) AS timestamp_ms, screen_name,
	element_selector, element_path_id, element_target_text, element_target_class, element_target_res_id
FROM path.events
WHERE project_id = {project_id:UUID}
	AND timestamp >= {from:DateTime64(3, 'UTC')}
	AND timestamp < {to:DateTime64(3, 'UTC')}
	AND ((event = {p0:String}) AND (screen_name = {p1:String}) AND (match(element_selector, {p2:String})))
ORDER BY timestamp DESC, event_id ASC
LIMIT 1 BY event_id
LIMIT 20
FORMAT JSONEachRow

-- params:
{
  "from": "2026-10-31 00:00:00.000",
  "p0": "$tap",
  "p1": "Home",
  "p2": "\u003eCardView(?::eq[(][0-9]+[)])?#cvPickup$",
  "project_id": "22222222-2222-4222-8222-222222222222",
  "to": "2026-11-30 00:00:00.000"
}

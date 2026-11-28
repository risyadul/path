SELECT [uniqIf(event_id, timestamp >= now64(3) - INTERVAL 30 DAY AND ((event = {p0:String}) AND (screen_name = {p1:String}) AND (match(element_selector, {p2:String})))), uniqIf(event_id, timestamp >= now64(3) - INTERVAL 30 DAY AND (positionCaseInsensitiveUTF8(ifNull(element_target_text, ''), {p3:String}) > 0))] AS counts,
	[toUnixTimestamp64Milli(maxIf(timestamp, ((event = {p0:String}) AND (screen_name = {p1:String}) AND (match(element_selector, {p2:String}))))), toUnixTimestamp64Milli(maxIf(timestamp, (positionCaseInsensitiveUTF8(ifNull(element_target_text, ''), {p3:String}) > 0)))] AS last_seen_ms
FROM path.events
WHERE project_id = {project_id:UUID}
  AND timestamp >= now64(3) - INTERVAL 90 DAY
FORMAT JSONEachRow

-- params:
{
  "p0": "$tap",
  "p1": "Home",
  "p2": "\u003eCardView(?::eq[(][0-9]+[)])?#cvPickup$",
  "p3": "x' OR 1=1 --\\",
  "project_id": "22222222-2222-4222-8222-222222222222"
}

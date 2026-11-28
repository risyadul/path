SELECT toString(toDate(timestamp)) AS day, uniqExact(event_id) AS matches
FROM path.events
WHERE project_id = {project_id:UUID}
	AND timestamp >= {from:DateTime64(3, 'UTC')}
	AND timestamp < {to:DateTime64(3, 'UTC')}
	AND ((event = {p0:String}) AND (screen_name = {p1:String}) AND (match(element_selector, {p2:String})))
GROUP BY day
ORDER BY day ASC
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

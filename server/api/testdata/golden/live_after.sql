SELECT * FROM (SELECT event_id, event, type,
	toUnixTimestamp64Milli(timestamp) AS timestamp_ms,
	toUnixTimestamp64Milli(received_at) AS received_at_ms,
	anonymous_id, user_id, person_id, session_id,
	screen_name, screen_seq, previous_screen,
	app_version, app_build, os_name, os_version, device_model, device_manufacturer,
	network_type, network_carrier, locale, sdk_name, sdk_version,
	network_method, network_path, network_status, network_duration_ms,
	if(length(properties) > {max_properties:UInt32}, '', properties) AS properties_json,
	toBool(length(properties) > {max_properties:UInt32}) AS properties_truncated,
	element_selector, element_path_id, element_interaction,
	element_target_class, element_target_res_id, element_target_text,
	element_x_dp, element_y_dp,
	toBool((received_at, event_id) > (fromUnixTimestamp64Milli({after_ms:Int64}, 'UTC'), {after_event_id:UUID})) AS after_cursor
FROM path.events
WHERE project_id = {project_id:UUID}
  AND timestamp >= now64(3) - INTERVAL 8 DAY
  AND received_at >= now64(3) - INTERVAL 24 HOUR
  AND received_at > fromUnixTimestamp64Milli({overlap_ms:Int64}, 'UTC')
ORDER BY after_cursor DESC, received_at ASC, event_id ASC
LIMIT 1 BY event_id
LIMIT {limit:UInt16})
ORDER BY received_at_ms ASC, event_id ASC
FORMAT JSONEachRow

-- params:
null

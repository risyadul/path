SELECT event_id, event, type,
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
	element_x_dp, element_y_dp
FROM path.events
WHERE project_id = {project_id:UUID} AND person_id IN {person_ids:Array(UUID)}
  AND (timestamp, event_id) < (fromUnixTimestamp64Milli({before_ms:Int64}, 'UTC'), {before_event_id:UUID})
ORDER BY timestamp DESC, event_id DESC
LIMIT 1 BY event_id
LIMIT {limit:UInt16}
FORMAT JSONEachRow

-- params:
null

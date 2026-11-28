package com.risyadul.path.internal.event

import com.risyadul.path.internal.Limits
import com.risyadul.path.internal.json.JsonWriter

/** Serializes events exactly as spec/schema/v1/event.json describes. */
internal class EventSerializer(
    private val device: DeviceInfo,
    private val sdkName: String,
    private val sdkVersion: String,
) {
    fun serialize(
        event: EventData,
        dynamic: DynamicContext,
    ): String {
        val json = JsonWriter()
        json.beginObject()
        json.field("event_id", event.eventId)
        json.field("event", event.name)
        json.field("type", event.type.wire)
        json.field("timestamp", event.timestamp)
        json.field("anonymous_id", event.identity.anonymousId)
        json.field("user_id", event.userId)
        event.previousId?.let { json.field("previous_id", it) }
        json.field("session_id", event.sessionId)
        json.name("properties").stringMap(event.properties)
        json.name("screen").beginObject()
        json.field("name", Limits.truncate(event.screen.name))
        json.name("seq").value(event.screen.seq)
        json.field("previous", event.screen.previous?.let(Limits::truncate))
        json.endObject()
        writeContext(json, event.identity.deviceId, dynamic)
        event.writeExtra?.invoke(json)
        json.endObject()
        return json.toString()
    }

    private fun writeContext(
        json: JsonWriter,
        deviceId: String,
        dynamic: DynamicContext,
    ) {
        json.name("context").beginObject()
        json.name("app").beginObject()
        text(json, "id", device.appId)
        text(json, "version", device.appVersion)
        text(json, "build", device.appBuild)
        json.endObject()
        json.name("device").beginObject()
        text(json, "model", device.model)
        text(json, "manufacturer", device.manufacturer)
        json.field("id", deviceId)
        json.endObject()
        json.name("os").beginObject()
        text(json, "name", OS_NAME)
        text(json, "version", device.osVersion)
        json.endObject()
        json.name("screen").beginObject()
        json.name("width").value(dimension(dynamic.widthDp))
        json.name("height").value(dimension(dynamic.heightDp))
        json.name("density").value(density(dynamic.density))
        json.endObject()
        json.name("network").beginObject()
        text(json, "type", dynamic.networkType)
        text(json, "carrier", dynamic.carrier)
        json.endObject()
        text(json, "locale", dynamic.locale)
        json.name("sdk").beginObject()
        text(json, "name", sdkName)
        text(json, "version", sdkVersion)
        json.endObject()
        json.endObject()
    }

    private fun text(
        json: JsonWriter,
        name: String,
        value: String,
    ) {
        json.field(name, Limits.truncate(value))
    }

    private fun dimension(value: Double): Double = if (value.isFinite()) value.coerceIn(0.0, MAX_DIMENSION) else 0.0

    private fun density(value: Double): Double =
        if (value.isFinite() &&
            value > 0.0
        ) {
            value.coerceAtMost(MAX_DENSITY)
        } else {
            1.0
        }

    private companion object {
        const val OS_NAME = "Android"
        const val MAX_DIMENSION = 100_000.0
        const val MAX_DENSITY = 100.0
    }
}

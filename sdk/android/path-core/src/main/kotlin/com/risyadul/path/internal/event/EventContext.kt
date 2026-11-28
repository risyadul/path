package com.risyadul.path.internal.event

import com.risyadul.path.internal.json.JsonWriter

/** Static per-process app and device facts. */
internal class DeviceInfo(
    val appId: String,
    val appVersion: String,
    val appBuild: String,
    val model: String,
    val manufacturer: String,
    val osVersion: String,
)

/** Values that can change while the process runs, read once per event on the worker. */
internal class DynamicContext(
    val widthDp: Double,
    val heightDp: Double,
    val density: Double,
    val networkType: String,
    val carrier: String,
    val locale: String,
)

internal class Identity(
    val anonymousId: String,
    val deviceId: String,
    val userId: String?,
)

internal enum class EventType(
    val wire: String,
) {
    TRACK("track"),
    SCREEN("screen"),
    IDENTIFY("identify"),
    ALIAS("alias"),
    AUTOCAPTURE("autocapture"),
    NETWORK_ERROR("network_error"),
}

/** One event after truncation, ready to serialize. */
@Suppress("LongParameterList") // Mirrors the event schema's top-level fields.
internal class EventData(
    val eventId: String,
    val type: EventType,
    val name: String,
    val timestamp: String,
    val identity: Identity,
    val userId: String?,
    val previousId: String?,
    val sessionId: String,
    val properties: Map<String, String>,
    val screen: ScreenState,
    /** Writes the type-specific `element` or `network` object, if any. */
    val writeExtra: ((JsonWriter) -> Unit)? = null,
)

package com.risyadul.path.internal.event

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
)

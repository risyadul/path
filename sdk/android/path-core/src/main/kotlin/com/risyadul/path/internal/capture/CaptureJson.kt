package com.risyadul.path.internal.capture

import com.risyadul.path.internal.Limits
import com.risyadul.path.internal.event.EventType
import com.risyadul.path.internal.json.JsonWriter

/**
 * Writes `element` and `network` objects within the limits of spec/schema/v1. Producers already
 * aim for the limits; this is the last line of defence so every serialized event conforms.
 */
internal object CaptureJson {
    private const val MAX_NODES = 30
    private const val TEXT_NODES = 4
    private const val LABEL = 64
    private const val MAX_INDEX = 10_000
    private const val MAX_COORDINATE = 100_000.0
    private const val MAX_METHOD = 16
    private const val MAX_PATH = 1024
    private const val MIN_STATUS = 400
    private const val MAX_STATUS = 599
    private const val MAX_DURATION = 3_600_000.0
    private const val ROOT_SELECTOR = "[root]"

    /** Returns the writer for the event's type-specific object, or null when it cannot conform. */
    fun writerFor(event: CapturedEvent): ((JsonWriter) -> Unit)? =
        when (event) {
            is AutocaptureEvent -> { json -> element(json, event.element) }
            is NetworkErrorEvent -> if (isValid(event.network)) { json -> network(json, event.network) } else null
        }

    fun typeOf(event: CapturedEvent): EventType =
        when (event) {
            is AutocaptureEvent -> EventType.AUTOCAPTURE
            is NetworkErrorEvent -> EventType.NETWORK_ERROR
        }

    fun element(
        json: JsonWriter,
        element: ElementData,
    ) {
        json.name("element").beginObject()
        json.field("selector", Limits.truncate(element.selector).ifEmpty { ROOT_SELECTOR })
        json.name("nodes").beginArray()
        element.nodes.asSequence().take(MAX_NODES).forEachIndexed { position, node ->
            json.beginObject()
            json.field("class", Limits.truncate(node.className))
            json.field("res_id", node.resId?.let(Limits::truncate))
            json.field("a11y_label", node.a11yLabel?.let { Limits.truncate(it, LABEL) })
            json.field("text", if (position < TEXT_NODES) node.text?.let { Limits.truncate(it, LABEL) } else null)
            json.name("index").value(node.index.coerceIn(0, MAX_INDEX).toLong())
            json.endObject()
        }
        json.endArray()
        json.field("path_id", element.pathId?.let(Limits::truncate))
        json.name("x_dp").value(coordinate(element.xDp))
        json.name("y_dp").value(coordinate(element.yDp))
        json.name("bounds").beginObject()
        json.name("x").value(coordinate(element.bounds.x))
        json.name("y").value(coordinate(element.bounds.y))
        json.name("w").value(size(element.bounds.width))
        json.name("h").value(size(element.bounds.height))
        json.endObject()
        json.field("interaction", element.interaction.wire)
        json.endObject()
    }

    /** Returns false when [network] cannot be sent as a valid `network` object. */
    fun isValid(network: NetworkData): Boolean =
        network.method.isNotEmpty() &&
            network.status in MIN_STATUS..MAX_STATUS &&
            network.path.startsWith('/') &&
            !network.path.startsWith("//") &&
            network.path.none { it == '?' || it == '#' || it.isWhitespace() }

    fun network(
        json: JsonWriter,
        network: NetworkData,
    ) {
        json.name("network").beginObject()
        json.field("method", Limits.truncate(network.method, MAX_METHOD))
        json.field("path", Limits.truncate(network.path, MAX_PATH))
        json.name("status").value(network.status.toLong())
        val duration = if (network.durationMs.isFinite()) network.durationMs.coerceIn(0.0, MAX_DURATION) else 0.0
        json.name("duration_ms").value(duration)
        json.endObject()
    }

    private fun coordinate(value: Double): Double =
        if (value.isFinite()) value.coerceIn(-MAX_COORDINATE, MAX_COORDINATE) else 0.0

    private fun size(value: Double): Double = if (value.isFinite()) value.coerceIn(0.0, MAX_COORDINATE) else 0.0
}

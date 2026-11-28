package com.risyadul.path.internal.capture

import androidx.annotation.RestrictTo

/**
 * Event payloads produced by Path's capture modules. Instances are immutable and are built on the
 * `path-core` worker thread by a [CapturePayload]; `path-core` enforces every schema limit again
 * when it serializes them, so producers only need to be close to the limits.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public fun interface CapturePayload {
    /** Runs on the `path-core` worker thread. Returns null to record nothing. */
    public fun build(): CapturedEvent?
}

@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public sealed class CapturedEvent(
    public val name: String,
    public val properties: Map<String, String>,
)

/** An `autocapture` event (spec/schema/v1/element.json). */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public class AutocaptureEvent(
    name: String,
    properties: Map<String, String>,
    public val element: ElementData,
) : CapturedEvent(name, properties)

/** A `network_error` event; [network] must describe an HTTP status from 400 to 599. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public class NetworkErrorEvent(
    name: String,
    properties: Map<String, String>,
    public val network: NetworkData,
) : CapturedEvent(name, properties)

@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public enum class Interaction(
    public val wire: String,
) {
    TAP("tap"),
    LONG_PRESS("long_press"),
    CHANGE("change"),
    SCROLL("scroll"),
    SWIPE("swipe"),
}

/** One element node. Only the first four nodes of an element may carry [text]. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public class ElementNode(
    public val className: String,
    public val resId: String?,
    public val a11yLabel: String?,
    public val text: String?,
    public val index: Int,
)

/** Target bounds in dp. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public class ElementBounds(
    public val x: Double,
    public val y: Double,
    public val width: Double,
    public val height: Double,
)

/** [nodes] lists the target first, then its ancestors from nearest to farthest. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
@Suppress("LongParameterList") // Mirrors spec/schema/v1/element.json.
public class ElementData(
    public val selector: String,
    public val nodes: List<ElementNode>,
    public val pathId: String?,
    public val xDp: Double,
    public val yDp: Double,
    public val bounds: ElementBounds,
    public val interaction: Interaction,
)

/** [path] is already redacted: no query, fragment, ids, emails or tokens. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public class NetworkData(
    public val method: String,
    public val path: String,
    public val status: Int,
    public val durationMs: Double,
)

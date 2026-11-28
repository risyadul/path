package com.risyadul.path.autocapture.internal

import android.content.res.Resources
import android.view.View
import androidx.annotation.WorkerThread
import com.risyadul.path.internal.capture.AutocaptureEvent
import com.risyadul.path.internal.capture.ElementBounds
import com.risyadul.path.internal.capture.ElementData
import com.risyadul.path.internal.capture.ElementNode
import com.risyadul.path.internal.capture.Interaction

/**
 * Worker-thread half of tap capture: resolves class and resource names (cached), builds the
 * selector and node list, converts pixels to dp and classifies rage and dead taps.
 * Used only from the `path-core` worker thread.
 */
@WorkerThread
internal class ElementBuilder(
    private val rageTaps: RageTapDetector = RageTapDetector(),
) {
    private val simpleNames = HashMap<Class<*>, String>()
    private val entryNames = HashMap<Int, String?>()

    fun build(tap: RawTap): AutocaptureEvent {
        val names = tap.nodes.map { node -> node.name ?: node.type?.let(::simpleName) ?: UNKNOWN }
        val resNames = tap.nodes.map { node -> node.resName ?: entryName(tap.resources, node.resId) }
        val density = if (tap.density > 0f) tap.density.toDouble() else 1.0
        val nodes =
            tap.nodes.take(TapCapturer.MAX_NODES).mapIndexed { position, node ->
                ElementNode(
                    className = names[position],
                    resId = resNames[position],
                    a11yLabel = node.label?.let { cut(it, LABEL) },
                    text = if (position < TapCapturer.TEXT_NODES) node.text?.let { cut(it, LABEL) } else null,
                    index = node.index,
                )
            }
        val element =
            ElementData(
                selector = selector(names, resNames, tap.nodes),
                nodes = nodes,
                pathId = tap.pathId,
                xDp = (tap.windowX - tap.targetLeft) / density,
                yDp = (tap.windowY - tap.targetTop) / density,
                bounds =
                    ElementBounds(
                        tap.targetLeft / density,
                        tap.targetTop / density,
                        tap.targetWidth / density,
                        tap.targetHeight / density,
                    ),
                interaction = tap.interaction,
            )
        val isRage =
            tap.interaction == Interaction.TAP &&
                rageTaps.onTap(tap.uptime, tap.windowX / density, tap.windowY / density)
        val properties = mapOf(RAGE_TAP to isRage.toString(), DEAD_TAP to tap.isDead.toString())
        val name = if (tap.interaction == Interaction.LONG_PRESS) LONG_PRESS_EVENT else TAP_EVENT
        return AutocaptureEvent(name, properties, element)
    }

    /** `[root]>Class:eq(i)#entry>…` from the root's child down to the target, cut from the root side. */
    private fun selector(
        names: List<String>,
        resNames: List<String?>,
        nodes: List<CapturedNode>,
    ): String {
        val segments = ArrayList<String>(nodes.size)
        segments.add(ROOT)
        for (position in nodes.size - 2 downTo 0) {
            val entry = resNames[position]?.let { "#$it" } ?: ""
            segments.add("${names[position]}:eq(${nodes[position].index})$entry")
        }
        val full = segments.joinToString(SEPARATOR)
        if (codePoints(full) <= MAX_SELECTOR) return full
        val kept = ArrayDeque<String>()
        var length = codePoints(ELLIPSIS)
        for (i in segments.size - 1 downTo 1) {
            val added = codePoints(segments[i]) + codePoints(SEPARATOR)
            if (length + added > MAX_SELECTOR && kept.isNotEmpty()) break
            kept.addFirst(segments[i])
            length += added
        }
        return cut(ELLIPSIS + SEPARATOR + kept.joinToString(SEPARATOR), MAX_SELECTOR)
    }

    private fun simpleName(type: Class<*>): String =
        simpleNames.getOrPut(type) { type.simpleName.ifEmpty { type.name.substringAfterLast('.') } }

    private fun entryName(
        resources: Resources?,
        id: Int,
    ): String? {
        if (resources == null || id == View.NO_ID || id ushr PACKAGE_SHIFT == 0) return null
        if (entryNames.containsKey(id)) return entryNames[id]
        val name =
            try {
                resources.getResourceEntryName(id)
            } catch (_: Resources.NotFoundException) {
                null
            }
        if (entryNames.size >= MAX_CACHED_IDS) entryNames.clear()
        entryNames[id] = name
        return name
    }

    companion object {
        const val TAP_EVENT = "\$tap"
        const val LONG_PRESS_EVENT = "\$long_press"
        const val RAGE_TAP = "\$rage_tap"
        const val DEAD_TAP = "\$dead_tap"
        private const val ROOT = "[root]"
        private const val SEPARATOR = ">"
        private const val ELLIPSIS = "…"
        private const val UNKNOWN = "View"
        private const val LABEL = 64
        private const val MAX_SELECTOR = 255
        private const val PACKAGE_SHIFT = 24
        private const val MAX_CACHED_IDS = 4_096

        private fun codePoints(value: String): Int = value.codePointCount(0, value.length)

        /** Cuts [value] to at most [max] code points without splitting a surrogate pair. */
        fun cut(
            value: String,
            max: Int,
        ): String = if (codePoints(value) <= max) value else value.substring(0, value.offsetByCodePoints(0, max))
    }
}

/** Flags a tap as a rage tap when at least 3 taps land within 1 s and 30 dp of each other. */
@WorkerThread
internal class RageTapDetector(
    private val windowMillis: Long = 1_000L,
    private val radiusDp: Double = 30.0,
    private val minTaps: Int = 3,
) {
    private val recent = ArrayDeque<Tap>()

    fun onTap(
        uptime: Long,
        xDp: Double,
        yDp: Double,
    ): Boolean {
        while (recent.isNotEmpty() && uptime - recent.first().uptime > windowMillis) recent.removeFirst()
        recent.addLast(Tap(uptime, xDp, yDp))
        if (recent.size > MAX_RECENT) recent.removeFirst()
        val nearby = recent.count { tap -> distance(tap, xDp, yDp) <= radiusDp }
        return nearby >= minTaps
    }

    private fun distance(
        tap: Tap,
        x: Double,
        y: Double,
    ): Double = Math.hypot(tap.xDp - x, tap.yDp - y)

    private class Tap(
        val uptime: Long,
        val xDp: Double,
        val yDp: Double,
    )

    private companion object {
        const val MAX_RECENT = 32
    }
}

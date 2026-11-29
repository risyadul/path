package com.risyadul.path.replay.internal.capture

import android.os.Build
import android.os.Handler
import android.view.FrameMetrics
import android.view.Window
import androidx.annotation.MainThread
import androidx.annotation.RequiresApi
import com.risyadul.path.internal.KillSwitch
import java.util.WeakHashMap

/**
 * Watches frame durations with FrameMetrics, delivered on the replay thread (never main), and
 * only while replay is active. Answers "was the last frame slow?" for the idle check, so replay
 * never captures right after a late frame. [FrameVerdict] judges each frame against its own
 * deadline where the platform reports one. Late frames do not count against replay: the app's
 * own jank would otherwise turn it off.
 */
@RequiresApi(Build.VERSION_CODES.O)
internal class FrameMonitor(
    private val handler: Handler,
    private val nanoTime: () -> Long = System::nanoTime,
) {
    private val listeners = WeakHashMap<Window, Window.OnFrameMetricsAvailableListener>()

    @Volatile
    private var lastFrameEndNanos = 0L

    @Volatile
    private var isLastFrameSlowFlag = false

    /** True when the most recent frame, finished within the last second, missed its deadline. */
    fun isLastFrameSlow(): Boolean = isLastFrameSlowFlag && nanoTime() - lastFrameEndNanos < RECENT_NANOS

    @MainThread
    fun attach(window: Window) {
        if (listeners.containsKey(window)) return
        @Suppress("DEPRECATION")
        val refresh = window.windowManager?.defaultDisplay?.refreshRate ?: DEFAULT_REFRESH
        val interval = (NANOS_PER_SECOND / refresh.coerceIn(MIN_REFRESH, MAX_REFRESH)).toLong()
        val listener =
            Window.OnFrameMetricsAvailableListener { _, metrics, _ ->
                KillSwitch.guard { onFrame(metrics, interval) }
            }
        try {
            window.addOnFrameMetricsAvailableListener(listener, handler)
            listeners[window] = listener
        } catch (_: IllegalStateException) {
            // Hardware acceleration is off for this window: no metrics, the idle check assumes fine frames.
        }
    }

    @MainThread
    fun detachAll() {
        for ((window, listener) in listeners) {
            try {
                window.removeOnFrameMetricsAvailableListener(listener)
            } catch (_: IllegalArgumentException) {
                // Already removed with its window.
            }
        }
        listeners.clear()
    }

    private fun onFrame(
        metrics: FrameMetrics,
        intervalNanos: Long,
    ) {
        val total = metrics.getMetric(FrameMetrics.TOTAL_DURATION)
        val start = metrics.getMetric(FrameMetrics.INTENDED_VSYNC_TIMESTAMP)
        isLastFrameSlowFlag = FrameVerdict.isSlow(total, deadlineOf(metrics), intervalNanos)
        lastFrameEndNanos = start + total
    }

    /** The frame's deadline on API 31+, else 0 so [FrameVerdict] uses the refresh interval. */
    private fun deadlineOf(metrics: FrameMetrics): Long =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) metrics.getMetric(FrameMetrics.DEADLINE) else 0L

    private companion object {
        const val NANOS_PER_SECOND = 1_000_000_000.0
        const val DEFAULT_REFRESH = 60f
        const val MIN_REFRESH = 24f
        const val MAX_REFRESH = 240f
        const val RECENT_NANOS = 1_000_000_000L
    }
}

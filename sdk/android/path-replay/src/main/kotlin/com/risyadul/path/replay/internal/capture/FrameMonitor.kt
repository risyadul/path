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
 * only while replay is active. Answers "was the last frame slow?" for the idle check and reports
 * janky frames that overlap a capture to [onCaptureJank] (self-protection).
 */
@RequiresApi(Build.VERSION_CODES.O)
internal class FrameMonitor(
    private val handler: Handler,
    private val onCaptureJank: () -> Unit,
    private val nanoTime: () -> Long = System::nanoTime,
) {
    private val listeners = WeakHashMap<Window, Window.OnFrameMetricsAvailableListener>()

    @Volatile
    private var lastFrameEndNanos = 0L

    @Volatile
    private var isLastFrameSlowFlag = false

    @Volatile
    private var captureStartNanos = Long.MAX_VALUE

    @Volatile
    private var captureEndNanos = Long.MIN_VALUE

    @Volatile
    private var lastStruckCapture = Long.MIN_VALUE

    /** True when the most recent frame, finished within the last second, missed its deadline. */
    fun isLastFrameSlow(): Boolean = isLastFrameSlowFlag && nanoTime() - lastFrameEndNanos < RECENT_NANOS

    /** Main thread: the capture's main-thread interval, for jank attribution. */
    fun markCapture(
        startNanos: Long,
        endNanos: Long,
    ) {
        captureStartNanos = startNanos
        captureEndNanos = endNanos
    }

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
        val end = start + total
        isLastFrameSlowFlag = total > intervalNanos * SLOW_FACTOR / FACTOR_DIVISOR
        lastFrameEndNanos = end
        val captureStart = captureStartNanos
        val overlaps = start <= captureEndNanos + intervalNanos && end >= captureStart
        if (overlaps && total > intervalNanos * JANK_FACTOR && lastStruckCapture != captureStart) {
            lastStruckCapture = captureStart
            onCaptureJank()
        }
    }

    private companion object {
        const val NANOS_PER_SECOND = 1_000_000_000.0
        const val DEFAULT_REFRESH = 60f
        const val MIN_REFRESH = 24f
        const val MAX_REFRESH = 240f
        const val SLOW_FACTOR = 3L
        const val FACTOR_DIVISOR = 2L
        const val JANK_FACTOR = 2L
        const val RECENT_NANOS = 1_000_000_000L
    }
}

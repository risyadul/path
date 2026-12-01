package com.risyadul.path.replay.internal.capture

import android.os.SystemClock
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Decides when a frame is captured. The main thread only bumps counters ([onDraw],
 * [onGeometryChanged]); the background ticker asks [shouldArm] at most `max_fps` times a second
 * and arms one idle-time capture when the window is dirty; the idle handler asks [onIdle] and
 * skips when the last frame was slow or the main-thread budget is spent. One capture is in
 * flight at a time. Plain logic, no Android types, so it is unit-tested directly.
 */
internal class CaptureGate {
    @Volatile
    private var drawGeneration = 0

    @Volatile
    private var walkedGeneration = 0

    /** Layout passes and scrolls only: the draws that can move views. */
    @Volatile
    private var geometryGeneration = 0

    @Volatile
    private var lastFinishedAt = Long.MIN_VALUE / 2

    @Volatile
    var minIntervalMillis: Long = DEFAULT_INTERVAL_MILLIS

    private val inFlight = AtomicBoolean()

    val isDirty: Boolean get() = drawGeneration != walkedGeneration
    val isInFlight: Boolean get() = inFlight.get()

    /** OnDrawListener: a counter bump, nothing else. Main thread. */
    fun onDraw() {
        drawGeneration++
    }

    /** OnGlobalLayoutListener / OnScrollChangedListener: a counter bump. Main thread. */
    fun onGeometryChanged() {
        drawGeneration++
        geometryGeneration++
    }

    /** Background ticker: true when an idle capture should be armed now (and marks it in flight). */
    fun shouldArm(nowMillis: Long): Boolean {
        if (!isDirty || nowMillis - lastFinishedAt < minIntervalMillis) return false
        return inFlight.compareAndSet(false, true)
    }

    /** Main-thread idle handler: whether to walk the tree now. A skip releases the slot. */
    fun onIdle(
        isLastFrameSlow: Boolean,
        isBudgetSpent: Boolean,
    ): IdleDecision {
        val decision =
            when {
                !isDirty -> IdleDecision.SKIP_CLEAN
                isLastFrameSlow -> IdleDecision.SKIP_SLOW_FRAME
                isBudgetSpent -> IdleDecision.SKIP_BUDGET
                else -> IdleDecision.CAPTURE
            }
        if (decision != IdleDecision.CAPTURE) inFlight.set(false)
        return decision
    }

    /** Called on main right before the walk; the snapshot is checked again when pixels arrive. */
    fun beginWalk(): Snapshot {
        val snapshot = Snapshot(drawGeneration, geometryGeneration)
        walkedGeneration = snapshot.draw
        return snapshot
    }

    /** The walk was aborted or the capture failed before pixels: stay dirty and release the slot. */
    fun abandon(nowMillis: Long) {
        walkedGeneration = NEVER
        finish(nowMillis)
    }

    /**
     * Whether pixels copied after [snapshot] still match the walked tree. Any draw in between makes
     * the frame stale: a draw can move content the mask rectangles were computed for. The recorder
     * then keeps it only if a second walk finds every mask where it was, so a looping animation
     * still records frames, never unmasked ones.
     */
    fun isFresh(snapshot: Snapshot): Boolean {
        if (drawGeneration == snapshot.draw) return true
        walkedGeneration = NEVER
        return false
    }

    /** True when no layout pass or scroll happened since [snapshot]'s walk. */
    fun isGeometryUnchanged(snapshot: Snapshot): Boolean = geometryGeneration == snapshot.geometry

    /** Draws since [snapshot]'s walk. */
    fun drawsSince(snapshot: Snapshot): Int = drawGeneration - snapshot.draw

    fun finish(nowMillis: Long) {
        lastFinishedAt = nowMillis
        inFlight.set(false)
    }

    class Snapshot(
        val draw: Int,
        val geometry: Int,
    )

    enum class IdleDecision {
        CAPTURE,
        SKIP_CLEAN,
        SKIP_SLOW_FRAME,
        SKIP_BUDGET,
    }

    companion object {
        const val DEFAULT_INTERVAL_MILLIS = 1_000L
        private const val NEVER = Int.MIN_VALUE
    }
}

/**
 * Turns replay off for the rest of the process when its own main-thread work costs too much:
 * [STRIKES] captures over the per-capture budget, or [STRIKES] times the shared rolling budget was
 * exceeded after a capture, within [STRIKE_WINDOW_MILLIS] of each other. Strikes older than the
 * window are forgotten, so a long session in an app that is only sometimes slow keeps replay. The
 * app's own janky frames are not strikes: replay just skips capturing after them. The controller
 * also persists the verdict for the app build, so later sessions and processes never pay the
 * strikes again. Thread-safe.
 */
internal class SelfProtection(
    private val onDisabled: (reason: String) -> Unit,
    private val clockMillis: () -> Long = SystemClock::elapsedRealtime,
) {
    private val overBudget = Strikes()
    private val rolling = Strikes()
    private val disabled = AtomicBoolean()

    val isDisabled: Boolean get() = disabled.get()

    fun onCaptureOverBudget() = strike(overBudget, REASON_CAPTURE_BUDGET)

    fun onRollingBudgetExceeded() = strike(rolling, REASON_ROLLING_BUDGET)

    private fun strike(
        strikes: Strikes,
        reason: String,
    ) {
        if (strikes.add(clockMillis()) && disabled.compareAndSet(false, true)) onDisabled(reason)
    }

    /** The times of the latest strikes of one kind. */
    private class Strikes {
        private val times = LongArray(STRIKES) { Long.MIN_VALUE }
        private var next = 0

        /** Records a strike; true when [STRIKES] of them fall within [STRIKE_WINDOW_MILLIS]. */
        @Synchronized
        fun add(nowMillis: Long): Boolean {
            times[next] = nowMillis
            next = (next + 1) % STRIKES
            val oldest = times[next]
            return oldest != Long.MIN_VALUE && nowMillis - oldest < STRIKE_WINDOW_MILLIS
        }
    }

    companion object {
        const val STRIKES = 3
        const val STRIKE_WINDOW_MILLIS = 60_000L
        const val REASON_CAPTURE_BUDGET = "capture_budget"
        const val REASON_ROLLING_BUDGET = "rolling_budget"
    }
}

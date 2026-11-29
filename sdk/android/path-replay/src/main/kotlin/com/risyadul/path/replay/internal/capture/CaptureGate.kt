package com.risyadul.path.replay.internal.capture

import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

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
    private var geometryGeneration = 0

    @Volatile
    private var walkedGeneration = 0

    @Volatile
    private var lastFinishedAt = Long.MIN_VALUE / 2

    @Volatile
    var minIntervalMillis: Long = DEFAULT_INTERVAL_MILLIS

    private val inFlight = AtomicBoolean()
    private val staleInARow = AtomicInteger()

    val isDirty: Boolean get() = drawGeneration != walkedGeneration
    val isInFlight: Boolean get() = inFlight.get()

    /** OnDrawListener: a counter bump, nothing else. Main thread. */
    fun onDraw() {
        drawGeneration++
    }

    /** OnGlobalLayoutListener / OnScrollChangedListener: a counter bump. Main thread. */
    fun onGeometryChanged() {
        geometryGeneration++
        drawGeneration++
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
     * the frame stale. After [MAX_STALE_IN_A_ROW] stale frames in a row (a looping animation),
     * a frame is accepted when no layout or scroll happened, since masked views did not move.
     */
    fun isFresh(snapshot: Snapshot): Boolean {
        if (drawGeneration == snapshot.draw) {
            staleInARow.set(0)
            return true
        }
        val stale = staleInARow.incrementAndGet()
        if (stale > MAX_STALE_IN_A_ROW && geometryGeneration == snapshot.geometry) {
            staleInARow.set(0)
            return true
        }
        walkedGeneration = NEVER
        return false
    }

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
        const val MAX_STALE_IN_A_ROW = 3
        private const val NEVER = Int.MIN_VALUE
    }
}

/**
 * Turns replay off for the rest of the process when it costs too much: [STRIKES] captures over
 * the per-capture budget, [STRIKES] times the shared rolling budget was exceeded after a capture,
 * or [STRIKES] janky frames overlapping a capture. The controller also persists the verdict for
 * the app build, so later sessions and processes never pay the strikes again. Thread-safe.
 */
internal class SelfProtection(
    private val onDisabled: (reason: String) -> Unit,
) {
    private val overBudget = AtomicInteger()
    private val rolling = AtomicInteger()
    private val jank = AtomicInteger()
    private val disabled = AtomicBoolean()

    val isDisabled: Boolean get() = disabled.get()

    fun onCaptureOverBudget() = strike(overBudget, REASON_CAPTURE_BUDGET)

    fun onRollingBudgetExceeded() = strike(rolling, REASON_ROLLING_BUDGET)

    fun onCaptureJank() = strike(jank, REASON_JANK)

    private fun strike(
        counter: AtomicInteger,
        reason: String,
    ) {
        if (counter.incrementAndGet() >= STRIKES && disabled.compareAndSet(false, true)) onDisabled(reason)
    }

    companion object {
        const val STRIKES = 3
        const val REASON_CAPTURE_BUDGET = "capture_budget"
        const val REASON_ROLLING_BUDGET = "rolling_budget"
        const val REASON_JANK = "jank"
    }
}

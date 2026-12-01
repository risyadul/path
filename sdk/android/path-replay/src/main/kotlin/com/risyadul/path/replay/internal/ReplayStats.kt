package com.risyadul.path.replay.internal

import java.util.concurrent.atomic.AtomicLong

/**
 * Replay counters for diagnostics, benchmarks and tests. Thread-safe. There is no telemetry
 * upload yet; [maskingRuleFallback] is the `path.config.masking_rule_fallback` counter.
 */
internal class ReplayStats {
    val framesCaptured = AtomicLong()
    val framesUnchanged = AtomicLong()
    val framesStale = AtomicLong()

    /** Frames drawn over during the copy and kept because a second walk found the same masks. */
    val framesRechecked = AtomicLong()
    val skippedSlowFrame = AtomicLong()
    val skippedBudget = AtomicLong()
    val capturesOverBudget = AtomicLong()
    val captureFailures = AtomicLong()
    val skippedPendingDraw = AtomicLong()
    val skippedClosingWindow = AtomicLong()
    val securePlaceholders = AtomicLong()
    val maskingRuleFallback = AtomicLong()
    val sessionsDisabled = AtomicLong()
    val chunksWritten = AtomicLong()
    val chunksDropped = AtomicLong()
    val chunksUploaded = AtomicLong()
    val chunksRejected = AtomicLong()

    /** Main-thread nanoseconds of the last captures (ring of [TIMINGS]). Main thread only: no lock. */
    private val timings = LongArray(TIMINGS)
    private var timingCount = 0

    @Volatile
    var disabledReason: String? = null

    fun recordMainThreadNanos(nanos: Long) {
        timings[timingCount % TIMINGS] = nanos
        timingCount++
    }

    fun mainThreadNanos(): LongArray = timings.copyOf(minOf(timingCount, TIMINGS))

    fun snapshot(): Map<String, Long> =
        mapOf(
            "frames_captured" to framesCaptured.get(),
            "frames_unchanged" to framesUnchanged.get(),
            "frames_stale" to framesStale.get(),
            "frames_rechecked" to framesRechecked.get(),
            "skipped_slow_frame" to skippedSlowFrame.get(),
            "skipped_budget" to skippedBudget.get(),
            "captures_over_budget" to capturesOverBudget.get(),
            "capture_failures" to captureFailures.get(),
            "skipped_pending_draw" to skippedPendingDraw.get(),
            "skipped_closing_window" to skippedClosingWindow.get(),
            "secure_placeholders" to securePlaceholders.get(),
            "masking_rule_fallback" to maskingRuleFallback.get(),
            "sessions_disabled" to sessionsDisabled.get(),
            "chunks_written" to chunksWritten.get(),
            "chunks_dropped" to chunksDropped.get(),
            "chunks_uploaded" to chunksUploaded.get(),
            "chunks_rejected" to chunksRejected.get(),
        )

    private companion object {
        const val TIMINGS = 256
    }
}

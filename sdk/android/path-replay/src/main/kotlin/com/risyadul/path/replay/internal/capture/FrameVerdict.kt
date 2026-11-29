package com.risyadul.path.replay.internal.capture

/**
 * Judges one frame for replay's idle check.
 *
 * On API 31+ FrameMetrics reports each frame's own deadline. High-refresh displays pipeline
 * frames, so a frame there may take two or three refresh intervals and still be on time; comparing
 * with the deadline keeps such frames from counting as slow. Without a usable deadline (API 26–30,
 * or a value outside 0..[MAX_DEADLINE_NANOS]) the interval-based rule applies.
 */
internal object FrameVerdict {
    /** True when the frame missed its deadline (else, with no deadline, took over 1.5 intervals). */
    fun isSlow(
        totalNanos: Long,
        deadlineNanos: Long,
        intervalNanos: Long,
    ): Boolean =
        if (hasDeadline(deadlineNanos)) {
            totalNanos > deadlineNanos
        } else {
            totalNanos > intervalNanos * SLOW_FACTOR / FACTOR_DIVISOR
        }

    private fun hasDeadline(deadlineNanos: Long): Boolean = deadlineNanos in 1..MAX_DEADLINE_NANOS

    private const val SLOW_FACTOR = 3L
    private const val FACTOR_DIVISOR = 2L

    /** A frame deadline is a few refresh intervals; anything over a second is not one. */
    private const val MAX_DEADLINE_NANOS = 1_000_000_000L
}

package com.risyadul.path.internal

import android.os.Looper
import android.os.SystemClock
import androidx.annotation.MainThread
import androidx.annotation.RestrictTo
import com.risyadul.path.BuildConfig

@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public fun interface NanoClock {
    public fun nanos(): Long
}

/**
 * Use [shared] for every SDK capture path on the main thread. Each call supplies its own limit,
 * and all calls draw from the same rolling one-second allowance.
 *
 * Give capture components a `budget: MainThreadBudget = MainThreadBudget.shared` parameter.
 * Tests can inject a fresh budget with their own clock and main-thread provider.
 */
@MainThread
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public class MainThreadBudget internal constructor(
    maxWindowPercent: Double,
    private val clock: NanoClock,
    mainThreadProvider: () -> Thread,
    private val failOnWrongThread: Boolean,
) {
    public constructor(
        maxWindowPercent: Double,
        clock: NanoClock = NanoClock { SystemClock.elapsedRealtimeNanos() },
        mainThreadProvider: () -> Thread = { Looper.getMainLooper().thread },
    ) : this(maxWindowPercent, clock, mainThreadProvider, failOnWrongThread = BuildConfig.DEBUG)

    @PublishedApi
    internal val mainThread: Thread = mainThreadProvider()

    private var maxWindowNanos: Long = windowNanosOf(maxWindowPercent)

    /**
     * Changes the rolling one-second allowance. For internal test builds only (path-replay's
     * `PathReplayOptions`); the SDK default stays in every build that reaches users. Main thread.
     */
    public fun setMaxWindowPercent(maxWindowPercent: Double) {
        maxWindowNanos = windowNanosOf(maxWindowPercent)
    }

    private fun windowNanosOf(maxWindowPercent: Double): Long {
        val percent = if (maxWindowPercent.isNaN()) 0.0 else maxWindowPercent.coerceIn(0.0, FULL_PERCENT)
        return (percent * (WINDOW_NANOS / FULL_PERCENT)).toLong()
    }

    private val buckets = RollingBuckets()
    private var depth = 0
    private var activeStart = 0L

    /**
     * Returns the verdict for this call, even when it is nested. The enclosing interval accounts
     * for nested work and bookkeeping. Failed calls are charged before their exception propagates.
     * Off-main calls bypass measurement and return [Report.notMeasured]. Only the SDK's own debug
     * variant (this library's BuildConfig.DEBUG) throws; published artifacts never do.
     */
    public inline fun measure(
        maxCallNanos: Long,
        block: () -> Unit,
    ): Report {
        if (Thread.currentThread() !== mainThread) {
            checkWrongThread()
            block()
            return Report.notMeasured
        }

        val start = beginMeasurement()
        val report: Report
        try {
            block()
        } finally {
            report = finishMeasurement(start, maxCallNanos)
        }
        return report
    }

    /**
     * Returns the rolling verdict before charging this check's own bookkeeping.
     * Off the main thread it returns false; only the SDK's own debug variant throws.
     */
    public fun isRollingBudgetExceeded(): Boolean {
        if (Thread.currentThread() !== mainThread) {
            checkWrongThread()
            return false
        }

        val now = clock.nanos()
        val exceeded = rollingNanosAt(now) > maxWindowNanos
        if (depth == 0) chargeBookkeeping(now)
        return exceeded
    }

    @PublishedApi
    internal fun checkWrongThread() {
        check(!failOnWrongThread) { "MainThreadBudget must be used on the main thread" }
    }

    @PublishedApi
    internal fun beginMeasurement(): Long {
        val start = clock.nanos()
        if (depth == 0) {
            buckets.advanceTo(start)
            activeStart = buckets.latestTime
        }
        depth++
        return start
    }

    @PublishedApi
    internal fun finishMeasurement(
        start: Long,
        maxCallNanos: Long,
    ): Report {
        val end = clock.nanos()
        val elapsed = (end - start).coerceAtLeast(0L)
        depth = (depth - 1).coerceAtLeast(0)
        val isOutermost = depth == 0
        if (isOutermost && elapsed > 0L) buckets.record(activeStart, end)

        val rollingNanos = rollingNanosAt(end)
        val report =
            Report(
                elapsed,
                rollingNanos,
                isCallBudgetExceeded = elapsed > maxCallNanos.coerceAtLeast(0L),
                isRollingBudgetExceeded = rollingNanos > maxWindowNanos,
            )
        if (isOutermost) chargeBookkeeping(end)
        return report
    }

    private fun rollingNanosAt(now: Long): Long {
        val completed = buckets.usageAt(now)
        val active = if (depth == 0) 0L else (now - activeStart).coerceIn(0L, WINDOW_NANOS)
        return (completed + active).coerceAtMost(WINDOW_NANOS)
    }

    private fun chargeBookkeeping(start: Long) {
        val end = clock.nanos()
        val chargeStart = if (start - buckets.latestTime < 0L) buckets.latestTime else start
        buckets.record(chargeStart, end)
    }

    /**
     * Usage and verdicts as of the end of the block, before this call's bookkeeping is charged.
     * The packed value uses bits 0–2 for the verdicts and measured flag, bits 3–32 for rolling
     * nanoseconds, and bits 33–63 for elapsed nanoseconds. An unmeasured report is all zeroes.
     */
    @JvmInline
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public value class Report private constructor(
        private val packed: Long,
    ) {
        internal constructor(
            elapsedNanos: Long,
            rollingNanos: Long,
            isCallBudgetExceeded: Boolean,
            isRollingBudgetExceeded: Boolean,
        ) : this(
            (elapsedNanos.coerceAtMost(Int.MAX_VALUE.toLong()) shl ELAPSED_SHIFT) or
                (rollingNanos shl ROLLING_SHIFT) or
                (if (isCallBudgetExceeded) CALL_EXCEEDED else 0L) or
                (if (isRollingBudgetExceeded) ROLLING_EXCEEDED else 0L) or
                MEASURED,
        )

        /** Duration capped at [Int.MAX_VALUE] nanoseconds. The call verdict uses the full duration. */
        public val elapsedNanos: Long get() = packed ushr ELAPSED_SHIFT

        public val rollingNanos: Long get() = (packed ushr ROLLING_SHIFT) and ROLLING_MASK
        public val isCallBudgetExceeded: Boolean get() = (packed and CALL_EXCEEDED) != 0L
        public val isRollingBudgetExceeded: Boolean get() = (packed and ROLLING_EXCEEDED) != 0L
        public val isMeasured: Boolean get() = (packed and MEASURED) != 0L

        @PublishedApi
        @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
        internal companion object {
            @PublishedApi
            internal val notMeasured: Report = Report(0L)

            private const val CALL_EXCEEDED = 1L
            private const val ROLLING_EXCEEDED = 2L
            private const val MEASURED = 4L
            private const val ROLLING_SHIFT = 3
            private const val ELAPSED_SHIFT = 33
            private const val ROLLING_MASK = (1L shl (ELAPSED_SHIFT - ROLLING_SHIFT)) - 1L
        }
    }

    /**
     * Keeps 64 buckets per second plus the partially expired bucket at the window boundary.
     * Prorating assumes usage is uniform within the oldest bucket. It overestimates when work
     * is concentrated in the expired part and underestimates when it is concentrated in the
     * retained part. The maximum error is ±3,906,250 ns (about ±3.906 ms, one quarter of a bucket),
     * reached when the window cuts the bucket in half and all usage fills just one half.
     * Record and expiry only visit buckets crossed, capped by the fixed ring size.
     */
    private class RollingBuckets {
        private val usage = LongArray(BUCKET_COUNT + 1)
        private var initialized = false
        private var current = 0
        private var bucketStart = 0L
        private var total = 0L
        var latestTime = 0L
            private set

        fun advanceTo(now: Long) {
            if (!initialized) {
                initialized = true
                bucketStart = now
                latestTime = now
            }
            if (now - latestTime <= 0L) return
            latestTime = now

            val offset = now - bucketStart
            if (offset >= 0L && offset < BUCKET_NANOS) return
            val crossed = offset / BUCKET_NANOS
            if (offset < 0L || crossed >= usage.size) {
                usage.fill(0L)
                total = 0L
            } else {
                repeat(crossed.toInt()) {
                    current = (current + 1) % usage.size
                    total -= usage[current]
                    usage[current] = 0L
                }
            }
            bucketStart = if (offset < 0L) now else now - offset % BUCKET_NANOS
        }

        fun record(
            start: Long,
            end: Long,
        ) {
            if (end - start <= 0L) return
            advanceTo(end)

            var unrecordedEnd = end
            var boundary = bucketStart
            var bucket = current
            repeat(usage.size) {
                val portion = unrecordedEnd - boundary
                if (portion > 0L) {
                    val remaining = unrecordedEnd - start
                    val charged = minOf(portion, remaining)
                    usage[bucket] += charged
                    total += charged
                    if (charged == remaining) return
                    unrecordedEnd = boundary
                }
                boundary -= BUCKET_NANOS
                bucket = (bucket + BUCKET_COUNT) % usage.size
            }
        }

        fun usageAt(now: Long): Long {
            advanceTo(now)
            val oldest = usage[(current + 1) % usage.size]
            val expiredPart = oldest * (latestTime - bucketStart) / BUCKET_NANOS
            return total - expiredPart
        }
    }

    private object Shared {
        val budget = MainThreadBudget(maxWindowPercent = SHARED_WINDOW_PERCENT)
    }

    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public companion object {
        /** The SDK-wide budget. Access and use it only on Android's main thread. */
        public val shared: MainThreadBudget get() = Shared.budget

        /** The SDK-wide allowance: 5% of each second (50 ms), about a quarter of Heap and Contentsquare. */
        private const val SHARED_WINDOW_PERCENT = 5.0

        private const val FULL_PERCENT = 100.0
        private const val WINDOW_NANOS = 1_000_000_000L
        private const val BUCKET_COUNT = 64
        private const val BUCKET_NANOS = WINDOW_NANOS / BUCKET_COUNT
    }
}

package com.risyadul.path.replay

/**
 * Replay settings for internal test builds. The defaults are the release budget: keep them in
 * builds that reach users.
 *
 * [maxCaptureMillis] is how long one capture may walk the view tree on the main thread before it is
 * abandoned, and the limit behind replay's self-protection (three captures over it within a minute
 * turn replay off for this app build). It is clamped to [DEFAULT_MAX_CAPTURE_MILLIS]..[MAX_CAPTURE_MILLIS].
 *
 * [mainThreadBudgetPercent] is the SDK-wide rolling main-thread allowance per second, shared by
 * replay and autocapture (three overruns within a minute turn replay off for this app build; taps
 * are skipped while it is spent). It is clamped to
 * [DEFAULT_MAIN_THREAD_BUDGET_PERCENT]..[MAX_MAIN_THREAD_BUDGET_PERCENT].
 *
 * Raise them only to try replay on slow test devices, such as emulators or low-end phones.
 * Performance numbers from such a build are not comparable with release builds.
 */
public class PathReplayOptions
    @JvmOverloads
    constructor(
        maxCaptureMillis: Int = DEFAULT_MAX_CAPTURE_MILLIS,
        mainThreadBudgetPercent: Int = DEFAULT_MAIN_THREAD_BUDGET_PERCENT,
    ) {
        public val maxCaptureMillis: Int = maxCaptureMillis.coerceIn(DEFAULT_MAX_CAPTURE_MILLIS, MAX_CAPTURE_MILLIS)

        public val mainThreadBudgetPercent: Int =
            mainThreadBudgetPercent.coerceIn(DEFAULT_MAIN_THREAD_BUDGET_PERCENT, MAX_MAIN_THREAD_BUDGET_PERCENT)

        public companion object {
            /** The release budget for one capture. */
            public const val DEFAULT_MAX_CAPTURE_MILLIS: Int = 8

            /** The largest per-capture budget accepted: one frame at 60 Hz. */
            public const val MAX_CAPTURE_MILLIS: Int = 16

            /** The release SDK-wide main-thread allowance: 5% of each second. */
            public const val DEFAULT_MAIN_THREAD_BUDGET_PERCENT: Int = 5

            /** The largest allowance accepted: 10% of each second. */
            public const val MAX_MAIN_THREAD_BUDGET_PERCENT: Int = 10
        }
    }

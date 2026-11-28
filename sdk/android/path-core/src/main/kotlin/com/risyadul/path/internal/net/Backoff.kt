package com.risyadul.path.internal.net

import java.text.ParseException
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.Random

/** Exponential backoff with full jitter: a uniform delay in [0, min(max, base * 2^attempt)]. */
internal class Backoff(
    private val random: Random,
    private val baseMillis: Long = BASE_MILLIS,
    private val maxMillis: Long = MAX_MILLIS,
) {
    fun delayMillis(attempt: Int): Long {
        val shift = attempt.coerceIn(0, MAX_SHIFT)
        val ceiling = minOf(maxMillis, baseMillis shl shift)
        return (random.nextDouble() * (ceiling + 1)).toLong().coerceAtMost(ceiling)
    }

    companion object {
        const val BASE_MILLIS = 1_000L
        const val MAX_MILLIS = 30_000L
        private const val MAX_SHIFT = 20
        private const val MILLIS_PER_SECOND = 1_000L

        /** Server-requested delays are honoured up to this cap so one bad header cannot stall uploads for days. */
        const val MAX_RETRY_AFTER_MILLIS = 30 * 60 * 1000L

        /** Parses delta-seconds or an HTTP-date; returns null when absent or malformed. */
        fun parseRetryAfter(
            value: String?,
            nowMillis: Long,
        ): Long? {
            val text = value?.trim()?.takeIf { it.isNotEmpty() } ?: return null
            val seconds = text.toLongOrNull()
            val millis =
                when {
                    seconds == null -> parseHttpDate(text)?.let { it - nowMillis }
                    seconds < 0 -> null
                    else -> minOf(seconds, MAX_RETRY_AFTER_MILLIS / MILLIS_PER_SECOND) * MILLIS_PER_SECOND
                }
            return millis?.coerceIn(0, MAX_RETRY_AFTER_MILLIS)
        }

        private fun parseHttpDate(text: String): Long? =
            try {
                SimpleDateFormat("EEE, dd MMM yyyy HH:mm:ss zzz", Locale.US).parse(text)?.time
            } catch (_: ParseException) {
                null
            }
    }
}

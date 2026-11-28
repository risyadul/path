package com.risyadul.path.internal.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Random

class BackoffTest {
    private class FixedRandom(
        private val value: Double,
    ) : Random() {
        override fun nextDouble(): Double = value
    }

    @Test
    fun fullJitterCeilingDoublesFromOneSecondAndCapsAt30Seconds() {
        val highest = Backoff(FixedRandom(0.999_999_999))
        val expected = listOf(1_000L, 2_000L, 4_000L, 8_000L, 16_000L, 30_000L, 30_000L)
        expected.forEachIndexed { attempt, ceiling -> assertEquals(ceiling, highest.delayMillis(attempt)) }
        assertEquals(30_000L, highest.delayMillis(Int.MAX_VALUE))
    }

    @Test
    fun fullJitterCanReachZero() {
        assertEquals(0L, Backoff(FixedRandom(0.0)).delayMillis(5))
    }

    @Test
    fun randomDelaysStayWithinTheCeiling() {
        val backoff = Backoff(Random(7))
        repeat(1_000) { attempt ->
            val delay = backoff.delayMillis(attempt % 8)
            assertTrue(delay in 0L..minOf(30_000L, 1_000L shl (attempt % 8)))
        }
    }

    @Test
    fun parsesRetryAfterSecondsAndHttpDates() {
        val now = 1_795_838_880_000L
        assertEquals(120_000L, Backoff.parseRetryAfter(" 120 ", now))
        assertEquals(0L, Backoff.parseRetryAfter("0", now))
        assertEquals(Backoff.MAX_RETRY_AFTER_MILLIS, Backoff.parseRetryAfter("999999999", now))
        assertEquals(30_000L, Backoff.parseRetryAfter("Sat, 28 Nov 2026 04:08:30 GMT", now))
        assertEquals(0L, Backoff.parseRetryAfter("Sat, 28 Nov 2026 04:07:00 GMT", now))
        assertNull(Backoff.parseRetryAfter(null, now))
        assertNull(Backoff.parseRetryAfter("soon", now))
        assertNull(Backoff.parseRetryAfter("-5", now))
    }
}

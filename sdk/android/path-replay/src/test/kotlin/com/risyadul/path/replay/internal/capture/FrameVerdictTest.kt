package com.risyadul.path.replay.internal.capture

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class FrameVerdictTest {
    @Test
    fun `pipelined 120 Hz frame within its deadline is not slow`() {
        // Measured on a Xiaomi 12T at 120 Hz: 22.6 ms total against a 26.7 ms deadline.
        assertFalse(FrameVerdict.isSlow(millis(22.6), millis(26.7), HZ_120))
    }

    @Test
    fun `frame past its deadline is slow`() {
        assertTrue(FrameVerdict.isSlow(millis(30.0), millis(26.7), HZ_120))
    }

    @Test
    fun `without a deadline the interval rule applies`() {
        assertTrue(FrameVerdict.isSlow(millis(26.0), NO_DEADLINE, HZ_60))
        assertFalse(FrameVerdict.isSlow(millis(24.0), NO_DEADLINE, HZ_60))
    }

    @Test
    fun `an implausible deadline falls back to the interval rule`() {
        val overOneSecond = 2_000_000_000L
        assertTrue(FrameVerdict.isSlow(millis(26.0), overOneSecond, HZ_60))
        assertTrue(FrameVerdict.isSlow(millis(26.0), -1L, HZ_60))
    }

    private fun millis(value: Double) = (value * NANOS_PER_MILLI).toLong()

    private companion object {
        const val NANOS_PER_MILLI = 1_000_000.0
        const val HZ_60 = 16_666_667L
        const val HZ_120 = 8_430_000L
        const val NO_DEADLINE = 0L
    }
}

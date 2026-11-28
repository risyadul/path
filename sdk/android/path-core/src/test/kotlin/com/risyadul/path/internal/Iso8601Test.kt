package com.risyadul.path.internal

import org.junit.Assert.assertEquals
import org.junit.Test
import java.util.TimeZone

class Iso8601Test {
    @Test
    fun formatsUtcWithMilliseconds() {
        assertEquals("2026-11-28T04:08:00.000Z", Iso8601.format(1_795_838_880_000L, 0))
        assertEquals("1970-01-01T00:00:00.001Z", Iso8601.format(1L, 0))
    }

    @Test
    fun formatsPositiveAndNegativeOffsets() {
        val instant = 1_795_838_880_123L
        assertEquals("2026-11-28T11:08:00.123+07:00", Iso8601.format(instant, 7 * HOUR))
        assertEquals("2026-11-28T00:38:00.123-03:30", Iso8601.format(instant, -(3 * HOUR + 30 * MINUTE)))
    }

    @Test
    fun handlesLeapDaysAndInstantsBefore1970() {
        assertEquals("2024-02-29T23:59:59.999Z", Iso8601.format(1_709_251_199_999L, 0))
        assertEquals("1969-12-31T23:59:59.999Z", Iso8601.format(-1L, 0))
    }

    @Test
    fun usesTheTimeZoneOffsetAtThatInstant() {
        val jakarta = TimeZone.getTimeZone("Asia/Jakarta")
        assertEquals("2026-11-28T11:08:00.000+07:00", Iso8601.format(1_795_838_880_000L, jakarta))
        val newYork = TimeZone.getTimeZone("America/New_York")
        assertEquals("2026-07-01T08:00:00.000-04:00", Iso8601.format(1_782_907_200_000L, newYork))
    }

    @Test
    fun fallsBackToUtcForOffsetsWithSeconds() {
        val odd = java.util.SimpleTimeZone(30_000, "odd")
        assertEquals("1970-01-01T00:00:00.000Z", Iso8601.format(0L, odd))
    }

    @Test
    fun matchesTheSpecDateTimePattern() {
        val pattern = Regex("^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(\\.\\d{1,9})?(Z|[+-]\\d{2}:\\d{2})$")
        for (offset in listOf(0, 7 * HOUR, -10 * HOUR, 5 * HOUR + 45 * MINUTE)) {
            val value = Iso8601.format(1_795_838_880_000L, offset)
            assert(pattern.matches(value)) { value }
        }
    }

    private companion object {
        const val MINUTE = 60_000
        const val HOUR = 60 * MINUTE
    }
}

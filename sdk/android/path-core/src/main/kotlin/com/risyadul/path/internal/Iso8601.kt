package com.risyadul.path.internal

import java.util.TimeZone

/** Thread-safe ISO-8601 formatting with millisecond precision and the local UTC offset. */
internal object Iso8601 {
    fun format(
        unixMillis: Long,
        timeZone: TimeZone = TimeZone.getDefault(),
    ): String {
        val offset = timeZone.getOffset(unixMillis)
        return format(unixMillis, if (offset % MILLIS_PER_MINUTE == 0L) offset else 0)
    }

    /** [offsetMillis] must be whole minutes; the schema has no seconds in offsets. */
    fun format(
        unixMillis: Long,
        offsetMillis: Int,
    ): String {
        val local = unixMillis + offsetMillis
        val days = Math.floorDiv(local, MILLIS_PER_DAY)
        val millisOfDay = Math.floorMod(local, MILLIS_PER_DAY)
        val builder = StringBuilder(MAX_LENGTH)
        appendDate(builder, days)
        builder.append('T')
        pad(builder, (millisOfDay / MILLIS_PER_HOUR).toInt(), 2)
        builder.append(':')
        pad(builder, (millisOfDay / MILLIS_PER_MINUTE % MINUTES_PER_HOUR).toInt(), 2)
        builder.append(':')
        pad(builder, (millisOfDay / MILLIS_PER_SECOND % SECONDS_PER_MINUTE).toInt(), 2)
        builder.append('.')
        pad(builder, (millisOfDay % MILLIS_PER_SECOND).toInt(), MILLIS_DIGITS)
        appendOffset(builder, offsetMillis)
        return builder.toString()
    }

    private fun appendOffset(
        builder: StringBuilder,
        offsetMillis: Int,
    ) {
        if (offsetMillis == 0) {
            builder.append('Z')
            return
        }
        val minutes = Math.abs(offsetMillis) / MILLIS_PER_MINUTE.toInt()
        builder.append(if (offsetMillis < 0) '-' else '+')
        pad(builder, minutes / MINUTES_PER_HOUR, 2)
        builder.append(':')
        pad(builder, minutes % MINUTES_PER_HOUR, 2)
    }

    /** Civil-from-days (Howard Hinnant), valid for the proleptic Gregorian calendar. */
    @Suppress("MagicNumber") // The algorithm's calendar constants.
    private fun appendDate(
        builder: StringBuilder,
        epochDays: Long,
    ) {
        val z = epochDays + DAYS_0000_TO_1970
        val era = Math.floorDiv(z, DAYS_PER_ERA)
        val dayOfEra = z - era * DAYS_PER_ERA
        val yearOfEra = (dayOfEra - dayOfEra / 1460 + dayOfEra / 36524 - dayOfEra / 146096) / 365
        val dayOfYear = dayOfEra - (365 * yearOfEra + yearOfEra / 4 - yearOfEra / 100)
        val mp = (5 * dayOfYear + 2) / 153
        val day = (dayOfYear - (153 * mp + 2) / 5 + 1).toInt()
        val month = (if (mp < 10) mp + 3 else mp - 9).toInt()
        val year = (yearOfEra + era * 400 + if (month <= 2) 1 else 0).toInt()
        pad(builder, year, 4)
        builder.append('-')
        pad(builder, month, 2)
        builder.append('-')
        pad(builder, day, 2)
    }

    private fun pad(
        builder: StringBuilder,
        value: Int,
        width: Int,
    ) {
        val text = value.toString()
        repeat(width - text.length) { builder.append('0') }
        builder.append(text)
    }

    private const val MAX_LENGTH = 29
    private const val MILLIS_DIGITS = 3
    private const val MILLIS_PER_SECOND = 1_000L
    private const val MILLIS_PER_MINUTE = 60_000L
    private const val MILLIS_PER_HOUR = 3_600_000L
    private const val MILLIS_PER_DAY = 86_400_000L
    private const val SECONDS_PER_MINUTE = 60
    private const val MINUTES_PER_HOUR = 60
    private const val DAYS_0000_TO_1970 = 719_468L
    private const val DAYS_PER_ERA = 146_097L
}

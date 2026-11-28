package com.risyadul.path.internal

import java.security.SecureRandom
import java.util.Random

/** RFC 9562 UUID version 7: 48-bit Unix milliseconds, version, 74 random bits, variant 10. */
internal class Uuid7(
    private val random: Random = SecureRandom(),
) {
    fun next(unixMillis: Long): String {
        val randA = random.nextInt() and RAND_A_MASK
        val randB = random.nextLong() and RAND_B_MASK
        val msb = ((unixMillis and TIMESTAMP_MASK) shl TIMESTAMP_SHIFT) or VERSION_BITS or randA.toLong()
        val lsb = VARIANT_BITS or randB
        return format(msb, lsb)
    }

    @Suppress("MagicNumber") // Fixed RFC 9562 text layout: 8-4-4-4-12 hex digits.
    private fun format(
        msb: Long,
        lsb: Long,
    ): String {
        val out = CharArray(UUID_LENGTH)
        writeHex(out, 0, msb ushr 32, 8)
        out[8] = '-'
        writeHex(out, 9, msb ushr 16, 4)
        out[13] = '-'
        writeHex(out, 14, msb, 4)
        out[18] = '-'
        writeHex(out, 19, lsb ushr 48, 4)
        out[23] = '-'
        writeHex(out, 24, lsb, 12)
        return String(out)
    }

    private fun writeHex(
        out: CharArray,
        offset: Int,
        value: Long,
        digits: Int,
    ) {
        var remaining = value
        for (index in digits - 1 downTo 0) {
            out[offset + index] = HEX[(remaining and NIBBLE_MASK).toInt()]
            remaining = remaining ushr NIBBLE_BITS
        }
    }

    private companion object {
        const val UUID_LENGTH = 36
        const val NIBBLE_MASK = 0xFL
        const val NIBBLE_BITS = 4
        const val TIMESTAMP_MASK = 0xFFFF_FFFF_FFFFL
        const val TIMESTAMP_SHIFT = 16
        const val VERSION_BITS = 0x7000L
        const val RAND_A_MASK = 0x0FFF
        const val RAND_B_MASK = 0x3FFF_FFFF_FFFF_FFFFL
        const val VARIANT_BITS = Long.MIN_VALUE
        val HEX = "0123456789abcdef".toCharArray()
    }
}

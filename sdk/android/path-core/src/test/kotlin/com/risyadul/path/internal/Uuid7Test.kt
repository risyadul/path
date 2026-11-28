package com.risyadul.path.internal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Random

class Uuid7Test {
    private val uuid = Uuid7(Random(42))

    @Test
    fun matchesTheSpecUuidV7Pattern() {
        repeat(1_000) {
            val value = uuid.next(System.currentTimeMillis())
            assertTrue(value, UUID_V7.matches(value))
        }
    }

    @Test
    fun encodesUnixMillisecondsInTheFirst48Bits() {
        val millis = 0x0192_3456_789AL
        val value = uuid.next(millis)
        assertTrue(value.startsWith("01923456-789a-7"))
        assertEquals(millis, value.replace("-", "").substring(0, 12).toLong(16))
    }

    @Test
    fun setsVersionAndVariantForExtremeRandomBits() {
        val allOnes =
            object : Random() {
                override fun nextInt(): Int = -1

                override fun nextLong(): Long = -1L
            }
        assertEquals("ffffffff-ffff-7fff-bfff-ffffffffffff", Uuid7(allOnes).next(-1L))
        val allZeros =
            object : Random() {
                override fun nextInt(): Int = 0

                override fun nextLong(): Long = 0L
            }
        assertEquals("00000000-0000-7000-8000-000000000000", Uuid7(allZeros).next(0L))
    }

    @Test
    fun valuesAreUniqueWithinOneMillisecond() {
        val values = HashSet<String>()
        repeat(10_000) { values.add(uuid.next(1_700_000_000_000L)) }
        assertEquals(10_000, values.size)
    }

    private companion object {
        val UUID_V7 = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
    }
}

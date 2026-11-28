package com.risyadul.path.internal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

class LimitsTest {
    @Test
    fun shortStringsAreReturnedUnchanged() {
        val value = "x".repeat(255)
        assertSame(value, Limits.truncate(value))
    }

    @Test
    fun truncatesByCodePointsWithoutSplittingSurrogatePairs() {
        val emoji = "\uD83D\uDE00"
        val value = emoji.repeat(300)
        val truncated = Limits.truncate(value)
        assertEquals(255, truncated.codePointCount(0, truncated.length))
        assertEquals(510, truncated.length)
        assertFalse(Character.isHighSurrogate(truncated.last()))

        val mixed = "a".repeat(254) + emoji + "b"
        assertEquals("a".repeat(254) + emoji, Limits.truncate(mixed))
    }

    @Test
    fun countsSupplementaryCharactersAsOneCodePoint() {
        val value = "\uD83D\uDE00".repeat(200)
        assertSame(value, Limits.truncate(value))
    }

    @Test
    fun propertiesAreStringifiedTruncatedAndFiltered() {
        val longName = "n".repeat(300)
        val result =
            Limits.properties(
                mapOf(
                    "string" to "v",
                    "int" to 3,
                    "long" to 4L,
                    "double" to 1.5,
                    "bool" to true,
                    "char" to 'c',
                    "enum" to Thread.State.NEW,
                    "nan" to Double.NaN,
                    "null" to null,
                    "list" to listOf(1),
                    "" to "empty name",
                    longName to "x".repeat(300),
                ),
            )
        assertEquals("v", result["string"])
        assertEquals("3", result["int"])
        assertEquals("4", result["long"])
        assertEquals("1.5", result["double"])
        assertEquals("true", result["bool"])
        assertEquals("c", result["char"])
        assertEquals("NEW", result["enum"])
        assertEquals("x".repeat(255), result["n".repeat(255)])
        assertNull(result["nan"])
        assertNull(result["null"])
        assertNull(result["list"])
        assertNull(result[""])
        assertEquals(8, result.size)
    }

    @Test
    fun keepsAtMost254PropertiesAndLetsLaterSourcesOverride() {
        val many = (0 until 300).associate { "p$it" to "v$it" }
        val result = Limits.properties(many, mapOf("p0" to "override", "extra" to "dropped"))
        assertEquals(254, result.size)
        assertEquals("override", result["p0"])
        assertNull(result["extra"])
        assertEquals("p253", result.keys.last())
    }

    @Test
    fun eventPropertiesWinOverSuperPropertiesWhenTheCapApplies() {
        val supers = (0 until 254).associate { "super_$it" to "s" }
        val merged = Limits.eventProperties(supers, mapOf("own" to 1, "super_3" to "event"))

        assertEquals(254, merged.size)
        assertEquals("1", merged["own"])
        assertEquals("event", merged["super_3"])
    }

    @Test
    fun superPropertiesFillTheRemainingRoom() {
        val merged = Limits.eventProperties(mapOf("plan" to "pro", "sku" to "S"), mapOf("sku" to "A1"))
        assertEquals(mapOf("plan" to "pro", "sku" to "A1"), merged)
    }
}

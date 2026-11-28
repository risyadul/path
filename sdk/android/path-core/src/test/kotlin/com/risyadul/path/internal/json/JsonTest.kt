package com.risyadul.path.internal.json

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class JsonTest {
    @Test
    fun writerEscapesAndReaderRoundTrips() {
        val tricky = "quote\" backslash\\ newline\n tab\t nul\u0000 bell\u0007 sep\u2028 emoji\uD83D\uDE00 é"
        val json =
            JsonWriter()
                .beginObject()
                .field(tricky, tricky)
                .field("null", null)
                .name("int")
                .value(42L)
                .name("double")
                .value(2.75)
                .name("whole")
                .value(852.0)
                .name("list")
                .beginArray()
                .value("a")
                .raw("{\"b\":true}")
                .endArray()
                .endObject()
                .toString()
        assertEquals(
            mapOf(
                tricky to tricky,
                "null" to null,
                "int" to 42L,
                "double" to 2.75,
                "whole" to 852L,
                "list" to listOf("a", mapOf("b" to true)),
            ),
            JsonReader.parse(json),
        )
    }

    @Test
    fun readerHandlesWhitespaceEscapesAndNumbers() {
        val parsed = JsonReader.parse(" { \"a\" : [ 1 , -2.5e1 , 9223372036854775808 ] , \"u\" : \"\\u00e9\\/\" } ")
        assertEquals(mapOf("a" to listOf(1L, -25.0, 9.223372036854775808E18), "u" to "é/"), parsed)
    }

    @Test
    fun readerRejectsMalformedDocuments() {
        val bad =
            listOf("", "{", "{\"a\":}", "[1,]", "{\"a\":1}x", "tru", "\"\u0001\"", "{a:1}", "\"\\x\"", "-", "01e")
        for (text in bad) {
            assertThrows(text, JsonFormatException::class.java) { JsonReader.parse(text) }
        }
    }

    @Test
    fun readerLimitsNestingDepth() {
        val deep = "[".repeat(40) + "]".repeat(40)
        assertThrows(JsonFormatException::class.java) { JsonReader.parse(deep) }
        val ok = "[".repeat(20) + "]".repeat(20)
        JsonReader.parse(ok)
    }

    @Test
    fun hugeNumbersAreRejectedInsteadOfBecomingInfinity() {
        assertThrows(JsonFormatException::class.java) { JsonReader.parse("1e400") }
    }
}

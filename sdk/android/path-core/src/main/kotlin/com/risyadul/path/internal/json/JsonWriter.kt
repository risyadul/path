package com.risyadul.path.internal.json

/** Minimal streaming JSON writer. Callers are responsible for valid nesting. */
@Suppress("TooManyFunctions") // Small fluent builder methods.
internal class JsonWriter(
    capacity: Int = DEFAULT_CAPACITY,
) {
    private val out = StringBuilder(capacity)
    private var needsComma = false

    fun beginObject(): JsonWriter = open('{')

    fun endObject(): JsonWriter = close('}')

    fun beginArray(): JsonWriter = open('[')

    fun endArray(): JsonWriter = close(']')

    fun name(name: String): JsonWriter {
        separate()
        quote(name)
        out.append(':')
        needsComma = false
        return this
    }

    fun value(value: String?): JsonWriter {
        separate()
        if (value == null) out.append("null") else quote(value)
        needsComma = true
        return this
    }

    fun value(value: Long): JsonWriter = raw(value.toString())

    fun value(value: Double): JsonWriter {
        require(value.isFinite()) { "JSON numbers must be finite" }
        val asLong = value.toLong()
        return raw(if (asLong.toDouble() == value) asLong.toString() else value.toString())
    }

    /** Appends an already-serialized JSON value verbatim. */
    fun raw(json: String): JsonWriter {
        separate()
        out.append(json)
        needsComma = true
        return this
    }

    fun field(
        name: String,
        value: String?,
    ): JsonWriter = name(name).value(value)

    fun stringMap(map: Map<String, String>): JsonWriter {
        beginObject()
        for ((key, value) in map) field(key, value)
        return endObject()
    }

    override fun toString(): String = out.toString()

    private fun open(token: Char): JsonWriter {
        separate()
        out.append(token)
        needsComma = false
        return this
    }

    private fun close(token: Char): JsonWriter {
        out.append(token)
        needsComma = true
        return this
    }

    private fun separate() {
        if (needsComma) out.append(',')
    }

    private fun quote(value: String) {
        out.append('"')
        for (char in value) {
            when (char) {
                '"' -> out.append("\\\"")
                '\\' -> out.append("\\\\")
                '\n' -> out.append("\\n")
                '\r' -> out.append("\\r")
                '\t' -> out.append("\\t")
                '\b' -> out.append("\\b")
                '\u000C' -> out.append("\\f")
                ' ' -> out.append("\\u2028")
                ' ' -> out.append("\\u2029")
                else -> if (char < ' ') appendUnicodeEscape(char) else out.append(char)
            }
        }
        out.append('"')
    }

    private fun appendUnicodeEscape(char: Char) {
        val hex = char.code.toString(HEX_RADIX)
        out.append("\\u")
        repeat(UNICODE_ESCAPE_DIGITS - hex.length) { out.append('0') }
        out.append(hex)
    }

    private companion object {
        const val DEFAULT_CAPACITY = 1024
        const val HEX_RADIX = 16
        const val UNICODE_ESCAPE_DIGITS = 4
    }
}

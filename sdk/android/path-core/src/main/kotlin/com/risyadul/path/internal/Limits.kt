package com.risyadul.path.internal

/** Schema limits from spec/schema/v1/event.json. Lengths count Unicode code points. */
internal object Limits {
    const val STRING = 255
    const val MAX_PROPERTIES = 254

    /** Returns [value] cut to at most [max] code points without splitting a surrogate pair. */
    fun truncate(
        value: String,
        max: Int = STRING,
    ): String {
        if (value.length <= max) return value
        if (value.codePointCount(0, value.length) <= max) return value
        return value.substring(0, value.offsetByCodePoints(0, max))
    }

    /**
     * Converts developer properties to the schema's string map: names and values are truncated,
     * empty names and unsupported or null values are skipped, and at most [MAX_PROPERTIES] are
     * kept in iteration order. Later entries override earlier ones with the same truncated name.
     */
    fun properties(vararg sources: Map<String, Any?>?): Map<String, String> {
        val result = LinkedHashMap<String, String>()
        for ((rawName, rawValue) in sources.asSequence().filterNotNull().flatMap { it.entries }) {
            val name = truncate(rawName)
            val value = stringify(rawValue)
            val hasRoom = result.size < MAX_PROPERTIES || name in result
            if (name.isNotEmpty() && value != null && hasRoom) result[name] = truncate(value)
        }
        return result
    }

    /** Only immutable scalar types are supported; anything else is dropped rather than guessed. */
    fun stringify(value: Any?): String? =
        when (value) {
            is String -> value
            is Boolean, is Int, is Long, is Short, is Byte, is Char -> value.toString()
            is Double -> if (value.isFinite()) value.toString() else null
            is Float -> if (value.isFinite()) value.toString() else null
            is java.math.BigDecimal -> value.toPlainString()
            is java.math.BigInteger -> value.toString()
            is Enum<*> -> value.name
            else -> null
        }
}

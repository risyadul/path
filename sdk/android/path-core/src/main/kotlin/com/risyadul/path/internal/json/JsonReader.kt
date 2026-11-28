package com.risyadul.path.internal.json

/** Thrown for malformed or too deeply nested JSON. */
internal class JsonFormatException(
    message: String,
) : Exception(message)

/**
 * Small recursive-descent parser for server responses. Objects become [Map], arrays [List],
 * numbers [Long] when integral and representable, otherwise [Double].
 */
@Suppress("TooManyFunctions") // One function per JSON production.
internal class JsonReader private constructor(
    private val text: String,
) {
    private var pos = 0

    private fun parseDocument(): Any? {
        val value = readValue(0)
        skipWhitespace()
        if (pos != text.length) fail("trailing content")
        return value
    }

    private fun readValue(depth: Int): Any? {
        if (depth > MAX_DEPTH) fail("nesting too deep")
        skipWhitespace()
        if (pos >= text.length) fail("unexpected end")
        return when (val char = text[pos]) {
            '{' -> readObject(depth)
            '[' -> readArray(depth)
            '"' -> readString()
            't' -> literal("true", true)
            'f' -> literal("false", false)
            'n' -> literal("null", null)
            else -> if (char == '-' || char in '0'..'9') readNumber() else fail("unexpected '$char'")
        }
    }

    private fun readObject(depth: Int): Map<String, Any?> {
        pos++
        val result = LinkedHashMap<String, Any?>()
        skipWhitespace()
        if (peek() == '}') {
            pos++
            return result
        }
        while (true) {
            skipWhitespace()
            if (peek() != '"') fail("expected a name")
            val name = readString()
            skipWhitespace()
            expect(':')
            result[name] = readValue(depth + 1)
            skipWhitespace()
            when (next()) {
                ',' -> continue
                '}' -> return result
                else -> fail("expected ',' or '}'")
            }
        }
    }

    private fun readArray(depth: Int): List<Any?> {
        pos++
        val result = ArrayList<Any?>()
        skipWhitespace()
        if (peek() == ']') {
            pos++
            return result
        }
        while (true) {
            result.add(readValue(depth + 1))
            skipWhitespace()
            when (next()) {
                ',' -> continue
                ']' -> return result
                else -> fail("expected ',' or ']'")
            }
        }
    }

    private fun readString(): String {
        pos++
        val builder = StringBuilder()
        while (true) {
            val char = next()
            when {
                char == '"' -> return builder.toString()
                char == '\\' -> builder.append(readEscape())
                char < ' ' -> fail("control character in string")
                else -> builder.append(char)
            }
        }
    }

    private fun readEscape(): Char =
        when (val char = next()) {
            '"', '\\', '/' -> char
            'b' -> '\b'
            'f' -> '\u000C'
            'n' -> '\n'
            'r' -> '\r'
            't' -> '\t'
            'u' -> {
                if (pos + UNICODE_DIGITS > text.length) fail("short unicode escape")
                val code =
                    text.substring(pos, pos + UNICODE_DIGITS).toIntOrNull(HEX_RADIX) ?: fail("bad unicode escape")
                pos += UNICODE_DIGITS
                code.toChar()
            }
            else -> fail("bad escape")
        }

    private fun readNumber(): Any {
        val start = pos
        if (peek() == '-') pos++
        while (pos < text.length && text[pos] in NUMBER_CHARS) pos++
        val token = text.substring(start, pos)
        val isIntegral = token.none { it == '.' || it == 'e' || it == 'E' }
        if (isIntegral) token.toLongOrNull()?.let { return it }
        return token.toDoubleOrNull()?.takeIf { it.isFinite() } ?: fail("bad number")
    }

    private fun literal(
        word: String,
        value: Any?,
    ): Any? {
        if (!text.startsWith(word, pos)) fail("bad literal")
        pos += word.length
        return value
    }

    private fun skipWhitespace() {
        while (pos < text.length && text[pos] in WHITESPACE) pos++
    }

    private fun peek(): Char = if (pos < text.length) text[pos] else fail("unexpected end")

    private fun next(): Char = peek().also { pos++ }

    private fun expect(char: Char) {
        if (next() != char) fail("expected '$char'")
    }

    private fun fail(reason: String): Nothing = throw JsonFormatException("$reason at $pos")

    companion object {
        private const val MAX_DEPTH = 32
        private const val UNICODE_DIGITS = 4
        private const val HEX_RADIX = 16
        private const val NUMBER_CHARS = "0123456789+-.eE"
        private const val WHITESPACE = " \n\r\t"

        /** Parses one JSON document or throws [JsonFormatException]. */
        fun parse(text: String): Any? = JsonReader(text).parseDocument()
    }
}

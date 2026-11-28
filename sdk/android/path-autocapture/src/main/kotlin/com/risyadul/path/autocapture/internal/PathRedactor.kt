package com.risyadul.path.autocapture.internal

import java.net.URLDecoder

/**
 * Turns URL path segments into a `network.path` value: empty segments are dropped and every
 * segment that looks like an id, email or token becomes `:id`. Queries and fragments never reach
 * it (callers pass path segments only). Kept segments stay percent-encoded.
 */
internal object PathRedactor {
    const val ID = ":id"
    private const val MIN_HEX = 8
    private const val MIN_TOKEN = 24
    private const val MIN_DIGIT_RUN = 5
    private val UUID = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")
    private val HEX = Regex("[0-9a-fA-F]+")
    private val TOKEN = Regex("[A-Za-z0-9_\\-.~=]+")
    private val DIGIT_RUN = Regex("\\d{$MIN_DIGIT_RUN,}")

    fun redact(encodedSegments: List<String>): String =
        encodedSegments
            .filter { it.isNotEmpty() }
            .joinToString(
                separator = "/",
                prefix = "/",
            ) { segment -> if (isIdentifier(decode(segment))) ID else segment }

    /** Strips a query and fragment from a developer-supplied template; null when unusable. */
    fun template(raw: String?): String? {
        val path = raw?.substringBefore('?')?.substringBefore('#') ?: return null
        val isValid = path.startsWith('/') && !path.startsWith("//") && path.none { it.isWhitespace() }
        return path.takeIf { isValid }
    }

    fun isIdentifier(segment: String): Boolean =
        segment.all { it.isDigit() } ||
            '@' in segment ||
            UUID.matches(segment) ||
            (segment.length >= MIN_HEX && HEX.matches(segment) && segment.any { it.isDigit() }) ||
            DIGIT_RUN.containsMatchIn(segment) ||
            isToken(segment)

    private fun isToken(segment: String): Boolean =
        segment.length >= MIN_TOKEN &&
            TOKEN.matches(segment) &&
            segment.any { it.isDigit() } &&
            segment.any { it.isLetter() }

    private fun decode(segment: String): String =
        try {
            URLDecoder.decode(segment.replace("+", "%2B"), Charsets.UTF_8.name())
        } catch (_: IllegalArgumentException) {
            segment
        }
}

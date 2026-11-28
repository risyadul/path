package com.risyadul.path.internal.event

import com.risyadul.path.internal.Uuid7
import com.risyadul.path.internal.json.JsonFormatException
import com.risyadul.path.internal.json.JsonReader
import com.risyadul.path.internal.json.JsonWriter

internal class Session(
    val id: String,
    val startedAt: Long,
    val lastActivityAt: Long,
)

/**
 * Rotates the session after more than [idleMillis] without events or more than [maxMillis] after
 * it started. Calls are timestamped on their caller threads, so events can reach the worker
 * slightly out of order: a timestamp up to [backwardToleranceMillis] before the session start
 * stays in the session; a larger backward step (a clock change) starts a new one.
 */
internal class SessionPolicy(
    private val uuid: Uuid7,
    private val idleMillis: Long = IDLE_MILLIS,
    private val maxMillis: Long = MAX_MILLIS,
    private val backwardToleranceMillis: Long = BACKWARD_TOLERANCE_MILLIS,
) {
    fun isExpired(
        current: Session,
        now: Long,
    ): Boolean =
        now - current.lastActivityAt > idleMillis ||
            now - current.startedAt > maxMillis ||
            current.startedAt - now > backwardToleranceMillis

    /** Returns the session for an event at [now]; a different instance id means it rotated. */
    fun advance(
        current: Session?,
        now: Long,
    ): Session =
        if (current == null || isExpired(current, now)) {
            Session(uuid.next(now), now, now)
        } else {
            Session(current.id, current.startedAt, maxOf(current.lastActivityAt, now))
        }

    companion object {
        const val IDLE_MILLIS = 30 * 60 * 1000L
        const val MAX_MILLIS = 24 * 60 * 60 * 1000L
        const val BACKWARD_TOLERANCE_MILLIS = 60 * 1000L
    }
}

/**
 * Screen context carried by every event. [seq] counts screens within the session, starting at 0;
 * before the first screen the name is empty and the sequence is 0.
 */
internal class ScreenState private constructor(
    val name: String,
    private val sequence: Long,
    val previous: String?,
) {
    val seq: Long get() = maxOf(sequence, 0L)
    val hasScreen: Boolean get() = sequence >= 0

    fun next(screenName: String): ScreenState =
        ScreenState(screenName, (sequence + 1).coerceAtMost(MAX_SEQ), if (hasScreen) name else null)

    /** A new session restarts the sequence at the current screen. */
    fun forNewSession(): ScreenState = if (hasScreen) ScreenState(name, 0, null) else NONE

    fun encode(): String =
        JsonWriter(ENCODED_CAPACITY)
            .beginObject()
            .field("name", name)
            .name("seq")
            .value(sequence)
            .field("previous", previous)
            .endObject()
            .toString()

    companion object {
        private const val MAX_SEQ = 1_000_000_000L
        private const val ENCODED_CAPACITY = 64
        val NONE = ScreenState("", -1, null)

        fun decode(encoded: String?): ScreenState {
            val map = parseObject(encoded) ?: return NONE
            val sequence = (map["seq"] as? Long)?.takeIf { it >= 0 } ?: return NONE
            val name = map["name"] as? String ?: return NONE
            return ScreenState(name, sequence.coerceAtMost(MAX_SEQ), map["previous"] as? String)
        }

        private fun parseObject(encoded: String?): Map<*, *>? =
            try {
                encoded?.let { JsonReader.parse(it) } as? Map<*, *>
            } catch (_: JsonFormatException) {
                null
            }
    }
}

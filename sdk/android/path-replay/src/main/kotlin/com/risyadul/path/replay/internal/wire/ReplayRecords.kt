@file:Suppress("MagicNumber") // Field numbers mirror spec/replay/v1/replay.proto.

package com.risyadul.path.replay.internal.wire

/** One `Record` of spec/replay/v1/replay.proto. [atMs] is Unix epoch milliseconds. */
internal sealed class ReplayRecord(
    val atMs: Long,
) {
    /** Approximate encoded size, used for chunk budgeting before encoding. */
    abstract val estimatedBytes: Int

    /** A masked frame. An empty [image] with [ImageFormat.UNSPECIFIED] marks a secure (FLAG_SECURE) window. */
    class Frame(
        atMs: Long,
        val image: ByteArray,
        val format: Int,
        val widthPx: Int,
        val heightPx: Int,
        val pxPerDp: Float,
    ) : ReplayRecord(atMs) {
        override val estimatedBytes: Int get() = image.size + SMALL_RECORD

        val isSecurePlaceholder: Boolean get() = image.isEmpty()
    }

    class Touch(
        atMs: Long,
        val phase: Int,
        val xDp: Float,
        val yDp: Float,
        val pointerId: Int,
    ) : ReplayRecord(atMs) {
        override val estimatedBytes: Int get() = SMALL_RECORD
    }

    class Screen(
        atMs: Long,
        val name: String,
        val seq: Long,
    ) : ReplayRecord(atMs) {
        override val estimatedBytes: Int get() = SMALL_RECORD + name.length * UTF8_MAX
    }

    class Event(
        atMs: Long,
        val eventId: String,
        val name: String,
        val type: String,
    ) : ReplayRecord(atMs) {
        override val estimatedBytes: Int get() = SMALL_RECORD + (eventId.length + name.length + type.length) * UTF8_MAX
    }

    class Viewport(
        atMs: Long,
        val widthDp: Float,
        val heightDp: Float,
        val orientation: Int,
    ) : ReplayRecord(atMs) {
        override val estimatedBytes: Int get() = SMALL_RECORD

        fun sameSize(other: Viewport?): Boolean =
            other != null && other.widthDp == widthDp && other.heightDp == heightDp && other.orientation == orientation
    }

    private companion object {
        const val SMALL_RECORD = 32
        const val UTF8_MAX = 3
    }
}

internal object ImageFormat {
    const val UNSPECIFIED = 0
    const val WEBP = 1
}

internal object TouchPhase {
    const val DOWN = 1
    const val MOVE = 2
    const val UP = 3
    const val CANCEL = 4
}

@Suppress("LongParameterList") // Mirrors ReplayContext.
internal class ReplayContextInfo(
    val appVersion: String,
    val appBuild: String,
    val osName: String,
    val osVersion: String,
    val deviceModel: String,
    val sdkName: String,
    val sdkVersion: String,
)

@Suppress("LongParameterList") // Mirrors the ReplayChunk header.
internal class ChunkHeader(
    val sessionId: String,
    val anonymousId: String,
    val userId: String?,
    val chunkIndex: Long,
    val startedAtMs: Long,
    val endedAtMs: Long,
    val context: ReplayContextInfo,
)

/** Encodes `ReplayChunk` messages with field numbers from spec/replay/v1/replay.proto. */
internal object ReplayEncoder {
    const val SCHEMA_VERSION = 1

    fun encodeChunk(
        header: ChunkHeader,
        records: List<ReplayRecord>,
    ): ByteArray {
        val estimated = records.sumOf { it.estimatedBytes } + HEADER_ESTIMATE
        val chunk = ProtoWriter(estimated)
        chunk.uint32(1, SCHEMA_VERSION)
        chunk.string(2, header.sessionId)
        chunk.string(3, header.anonymousId)
        chunk.string(4, header.userId)
        chunk.uint64(5, header.chunkIndex)
        chunk.int64(6, header.startedAtMs)
        chunk.int64(7, header.endedAtMs)
        chunk.message(8, context(header.context))
        val record = ProtoWriter()
        val body = ProtoWriter()
        for (item in records) {
            record.reset()
            body.reset()
            record.int64(1, item.atMs)
            writeKind(record, body, item)
            chunk.message(RECORDS_FIELD, record)
        }
        return chunk.toByteArray()
    }

    private fun context(info: ReplayContextInfo): ProtoWriter =
        ProtoWriter().apply {
            string(1, info.appVersion)
            string(2, info.appBuild)
            string(3, info.osName)
            string(4, info.osVersion)
            string(5, info.deviceModel)
            string(6, info.sdkName)
            string(7, info.sdkVersion)
        }

    private fun writeKind(
        record: ProtoWriter,
        body: ProtoWriter,
        item: ReplayRecord,
    ) {
        val field =
            when (item) {
                is ReplayRecord.Frame -> {
                    body.bytes(1, item.image)
                    body.enumValue(2, item.format)
                    body.uint32(3, item.widthPx)
                    body.uint32(4, item.heightPx)
                    body.float(5, item.pxPerDp)
                    2
                }
                is ReplayRecord.Touch -> {
                    body.enumValue(1, item.phase)
                    body.float(2, item.xDp)
                    body.float(3, item.yDp)
                    body.uint32(4, item.pointerId)
                    3
                }
                is ReplayRecord.Screen -> {
                    body.string(1, item.name)
                    body.uint64(2, item.seq)
                    4
                }
                is ReplayRecord.Event -> {
                    body.string(1, item.eventId)
                    body.string(2, item.name)
                    body.string(3, item.type)
                    5
                }
                is ReplayRecord.Viewport -> {
                    body.float(1, item.widthDp)
                    body.float(2, item.heightDp)
                    body.uint32(3, item.orientation)
                    6
                }
            }
        record.message(field, body)
    }

    private const val RECORDS_FIELD = 9
    private const val HEADER_ESTIMATE = 512
}

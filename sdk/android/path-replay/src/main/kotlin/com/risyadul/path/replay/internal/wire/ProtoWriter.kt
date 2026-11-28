package com.risyadul.path.replay.internal.wire

/**
 * Minimal proto3 encoder: varints, 32-bit floats and length-delimited fields into a growable
 * buffer. Proto3 defaults (0, empty) are skipped like protoc does. No runtime dependency.
 * Not thread-safe; used only on the replay background thread.
 */
@Suppress("TooManyFunctions") // One writer per proto3 scalar type.
internal class ProtoWriter(
    initialCapacity: Int = DEFAULT_CAPACITY,
) {
    private var buffer = ByteArray(initialCapacity.coerceAtLeast(MIN_CAPACITY))

    var size: Int = 0
        private set

    fun toByteArray(): ByteArray = buffer.copyOf(size)

    fun reset() {
        size = 0
    }

    fun uint32(
        field: Int,
        value: Int,
    ) {
        if (value == 0) return
        tag(field, WIRE_VARINT)
        varint(value.toLong() and UINT32_MASK)
    }

    fun uint64(
        field: Int,
        value: Long,
    ) {
        if (value == 0L) return
        tag(field, WIRE_VARINT)
        varint(value)
    }

    /** `int64`: negative values take ten bytes (two's complement), as in protoc. */
    fun int64(
        field: Int,
        value: Long,
    ) = uint64(field, value)

    fun enumValue(
        field: Int,
        value: Int,
    ) {
        if (value == 0) return
        tag(field, WIRE_VARINT)
        varint(value.toLong())
    }

    fun float(
        field: Int,
        value: Float,
    ) {
        if (value == 0f && 1f / value > 0f) return
        tag(field, WIRE_FIXED32)
        val bits = java.lang.Float.floatToIntBits(value)
        ensure(FIXED32_BYTES)
        for (i in 0 until FIXED32_BYTES) buffer[size++] = (bits ushr (BYTE_BITS * i)).toByte()
    }

    fun string(
        field: Int,
        value: String?,
    ) {
        if (value.isNullOrEmpty()) return
        bytes(field, value.toByteArray(Charsets.UTF_8))
    }

    fun bytes(
        field: Int,
        value: ByteArray,
        offset: Int = 0,
        length: Int = value.size,
    ) {
        if (length == 0) return
        tag(field, WIRE_LENGTH)
        varint(length.toLong())
        ensure(length)
        System.arraycopy(value, offset, buffer, size, length)
        size += length
    }

    /** Writes [message] as an embedded message, even when it is empty (oneof members must be present). */
    fun message(
        field: Int,
        message: ProtoWriter,
    ) {
        tag(field, WIRE_LENGTH)
        varint(message.size.toLong())
        ensure(message.size)
        System.arraycopy(message.buffer, 0, buffer, size, message.size)
        size += message.size
    }

    private fun tag(
        field: Int,
        wireType: Int,
    ) {
        varint(((field shl TAG_SHIFT) or wireType).toLong() and UINT32_MASK)
    }

    private fun varint(value: Long) {
        ensure(MAX_VARINT_BYTES)
        var remaining = value
        while (remaining and SEVEN_BITS.inv() != 0L) {
            buffer[size++] = ((remaining and SEVEN_BITS) or CONTINUATION).toByte()
            remaining = remaining ushr SEVEN
        }
        buffer[size++] = remaining.toByte()
    }

    private fun ensure(extra: Int) {
        val needed = size + extra
        if (needed <= buffer.size) return
        buffer = buffer.copyOf(maxOf(needed, buffer.size * 2))
    }

    companion object {
        const val WIRE_VARINT = 0
        const val WIRE_FIXED64 = 1
        const val WIRE_LENGTH = 2
        const val WIRE_FIXED32 = 5
        private const val TAG_SHIFT = 3
        private const val DEFAULT_CAPACITY = 256
        private const val MIN_CAPACITY = 16
        private const val FIXED32_BYTES = 4
        private const val BYTE_BITS = 8
        private const val MAX_VARINT_BYTES = 10
        private const val SEVEN = 7
        private const val SEVEN_BITS = 0x7FL
        private const val CONTINUATION = 0x80L
        private const val UINT32_MASK = 0xFFFFFFFFL
    }
}

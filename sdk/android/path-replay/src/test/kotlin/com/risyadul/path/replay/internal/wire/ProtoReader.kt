package com.risyadul.path.replay.internal.wire

/**
 * Test-only protobuf decoder: parses a message into field number → values, where a value is a
 * Long (varint), Int bits (fixed32), Long bits (fixed64) or ByteArray (length-delimited).
 */
class ProtoMessage(
    val fields: Map<Int, List<Any>>,
) {
    fun varint(field: Int): Long = (fields[field]?.single() as Long?) ?: 0L

    fun string(field: Int): String = bytes(field)?.toString(Charsets.UTF_8) ?: ""

    fun bytes(field: Int): ByteArray? = fields[field]?.single() as ByteArray?

    fun float(field: Int): Float = (fields[field]?.single() as Int?)?.let(java.lang.Float::intBitsToFloat) ?: 0f

    fun message(field: Int): ProtoMessage? = bytes(field)?.let(ProtoReader::parse)

    fun messages(field: Int): List<ProtoMessage> = fields[field].orEmpty().map { ProtoReader.parse(it as ByteArray) }

    fun has(field: Int): Boolean = fields.containsKey(field)
}

object ProtoReader {
    fun parse(bytes: ByteArray): ProtoMessage {
        val fields = LinkedHashMap<Int, MutableList<Any>>()
        var position = 0

        fun varint(): Long {
            var result = 0L
            var shift = 0
            while (true) {
                val b = bytes[position++].toInt() and 0xFF
                result = result or ((b and 0x7F).toLong() shl shift)
                if (b and 0x80 == 0) return result
                shift += 7
                require(shift < 64) { "varint too long" }
            }
        }

        while (position < bytes.size) {
            val tag = varint()
            val field = (tag ushr 3).toInt()
            require(field > 0) { "invalid field 0" }
            val value: Any =
                when ((tag and 7).toInt()) {
                    ProtoWriter.WIRE_VARINT -> varint()
                    ProtoWriter.WIRE_FIXED32 -> {
                        var bits = 0
                        for (i in 0 until 4) bits = bits or ((bytes[position++].toInt() and 0xFF) shl (8 * i))
                        bits
                    }
                    ProtoWriter.WIRE_FIXED64 -> {
                        var bits = 0L
                        for (i in 0 until 8) bits = bits or ((bytes[position++].toLong() and 0xFF) shl (8 * i))
                        bits
                    }
                    ProtoWriter.WIRE_LENGTH -> {
                        val length = varint().toInt()
                        require(length >= 0 && position + length <= bytes.size) { "truncated field $field" }
                        bytes.copyOfRange(position, position + length).also { position += length }
                    }
                    else -> error("unsupported wire type in tag $tag")
                }
            fields.getOrPut(field, ::ArrayList).add(value)
        }
        return ProtoMessage(fields)
    }
}

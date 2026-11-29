package com.risyadul.path.internal.net

import com.risyadul.path.internal.json.JsonFormatException
import com.risyadul.path.internal.json.JsonReader
import com.risyadul.path.internal.store.PathDatabase
import com.risyadul.path.internal.store.StoredEvent
import java.io.ByteArrayOutputStream
import java.util.zip.GZIPOutputStream

/** Wire encoding of `POST /v1/batch` requests and responses. */
internal object BatchCodec {
    const val STATUS_ACCEPTED = "accepted"
    const val STATUS_DROP = "drop"
    private const val ENVELOPE_OVERHEAD = 160
    private const val GZIP_RATIO_HINT = 4
    private const val GZIP_HEADER_BYTES = 32

    /** Builds the envelope by splicing the stored event JSON; events are not re-serialized. */
    fun envelope(
        sentAt: String,
        batchId: String,
        rows: List<StoredEvent>,
    ): String {
        val builder = StringBuilder(ENVELOPE_OVERHEAD + rows.sumOf { it.json.length + 1 })
        builder.append("{\"schema_version\":1,\"sent_at\":\"").append(sentAt)
        builder.append("\",\"batch_id\":\"").append(batchId).append("\",\"events\":[")
        rows.forEachIndexed { index, row ->
            if (index > 0) builder.append(',')
            builder.append(row.json)
        }
        return builder.append("]}").toString()
    }

    fun gzip(text: String): ByteArray {
        val bytes = ByteArrayOutputStream(text.length / GZIP_RATIO_HINT + GZIP_HEADER_BYTES)
        GZIPOutputStream(bytes).use { it.write(text.toByteArray(Charsets.UTF_8)) }
        return bytes.toByteArray()
    }

    /**
     * Reads per-event statuses by request index. Unknown fields, out-of-range indexes and malformed
     * entries are ignored, leaving that index null. Returns null when the body is unreadable.
     */
    fun statuses(
        body: String?,
        size: Int,
    ): Array<String?>? {
        val root =
            try {
                body?.let { JsonReader.parse(it) } as? Map<*, *>
            } catch (_: JsonFormatException) {
                null
            }
        val results = root?.get("results") as? List<*> ?: return null
        val statuses = arrayOfNulls<String>(size)
        results.filterIsInstance<Map<*, *>>().forEach { result ->
            val index = (result["index"] as? Long)?.takeIf { it in 0 until size }?.toInt()
            if (index != null) statuses[index] = result["status"] as? String
        }
        return statuses
    }
}

/**
 * The batch on the wire or waiting for a retry, persisted so it survives process death. While it
 * exists only its rows (or the ones still queued) are sent, always under its batch id: the spec
 * says a batch id identifies one exact event set, so it must never carry rows it has not carried
 * before. Upload thread only.
 */
internal class InflightBatch(
    private val database: PathDatabase,
) {
    class Entry(
        val batchId: String,
        val ids: List<Long>,
    )

    private var entry: Entry? = null
    private var isLoaded = false

    fun current(): Entry? {
        if (!isLoaded) {
            isLoaded = true
            entry = decode(database.kvGet(KEY))
        }
        return entry
    }

    fun start(
        batchId: String,
        ids: List<Long>,
    ) {
        save(Entry(batchId, ids))
    }

    /** Keeps the batch id for the subset of rows that still has to be resent. */
    fun retain(ids: List<Long>) {
        val current = current() ?: return
        if (ids != current.ids) save(Entry(current.batchId, ids))
    }

    fun clear() {
        if (current() != null) save(null)
    }

    private fun save(value: Entry?) {
        isLoaded = true
        entry = value
        database.kvPut(mapOf(KEY to value?.let { "${it.batchId}:${it.ids.joinToString(",")}" }))
    }

    private fun decode(encoded: String?): Entry? {
        val separator = encoded?.indexOf(':') ?: return null
        if (separator <= 0) return null
        val ids = encoded.substring(separator + 1).split(',').map { it.toLongOrNull() ?: return null }
        return Entry(encoded.substring(0, separator), ids)
    }

    companion object {
        const val KEY = "upload.inflight"
    }
}

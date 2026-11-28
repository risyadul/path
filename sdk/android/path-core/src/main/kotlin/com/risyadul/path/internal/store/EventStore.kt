package com.risyadul.path.internal.store

import android.content.ContentValues
import java.util.concurrent.atomic.AtomicLong

internal class StoredEvent(
    val id: Long,
    val size: Int,
    val json: String,
)

/** Queue caps: the oldest rows are dropped first when any cap is exceeded. */
internal class QueueLimits(
    val maxCount: Int = MAX_COUNT,
    val maxBytes: Long = MAX_BYTES,
    val maxAgeMillis: Long = MAX_AGE_MILLIS,
) {
    private companion object {
        const val MAX_COUNT = 10_000
        const val MAX_BYTES = 10L * 1024 * 1024
        const val MAX_AGE_MILLIS = 7L * 24 * 60 * 60 * 1000
    }
}

/**
 * Disk-backed FIFO of serialized events, used from the SDK's background threads. It never takes a
 * Kotlin monitor, so SQLite's own connection locking is the only synchronization. Count and byte
 * totals are cached and re-read from the covering index after deletes.
 */
@Suppress("TooManyFunctions") // Queue reads, writes and cap maintenance.
internal class EventStore(
    private val database: PathDatabase,
    private val limits: QueueLimits = QueueLimits(),
) {
    private val cachedCount = AtomicLong(UNKNOWN)
    private val cachedBytes = AtomicLong(UNKNOWN)
    private val lastAgeTrimAt = AtomicLong(UNKNOWN)

    /** Appends one event and returns how many old rows were dropped to respect the caps. */
    fun append(
        createdAt: Long,
        json: String,
    ): Int {
        val size = utf8Length(json)
        val row = ContentValues(COLUMNS)
        row.put("created_at", createdAt)
        row.put("size", size)
        row.put("json", json)
        database.writableDatabase.insertOrThrow("events", null, row)
        if (cachedCount.get() == UNKNOWN) refreshTotals()
        val count = cachedCount.incrementAndGet()
        val bytes = cachedBytes.addAndGet(size.toLong())
        val lastTrim = lastAgeTrimAt.get()
        val ageTrimDue = lastTrim == UNKNOWN || createdAt < lastTrim || createdAt - lastTrim >= AGE_TRIM_INTERVAL_MILLIS
        return if (ageTrimDue || count > limits.maxCount || bytes > limits.maxBytes) enforceCaps(createdAt) else 0
    }

    /** Oldest rows, at most [maxCount] and [maxBytes] in total, but always at least one row. */
    fun oldest(
        maxCount: Int,
        maxBytes: Long,
    ): List<StoredEvent> {
        val result = ArrayList<StoredEvent>(minOf(maxCount, BATCH_HINT))
        var bytes = 0L
        database.readableDatabase
            .rawQuery("SELECT id, size, json FROM events ORDER BY id LIMIT ?", arrayOf(maxCount.toString()))
            .use { cursor ->
                while (cursor.moveToNext()) {
                    val size = cursor.getInt(1)
                    if (result.isNotEmpty() && bytes + size > maxBytes) break
                    bytes += size
                    result.add(StoredEvent(cursor.getLong(0), size, cursor.getString(2)))
                }
            }
        return result
    }

    /** The rows among [ids] that are still queued, oldest first. */
    fun byIds(ids: Collection<Long>): List<StoredEvent> {
        val result = ArrayList<StoredEvent>(ids.size)
        ids.sorted().chunked(MAX_SQL_ARGS).forEach { chunk ->
            val placeholders = chunk.joinToString(",") { "?" }
            database.readableDatabase
                .rawQuery(
                    "SELECT id, size, json FROM events WHERE id IN ($placeholders) ORDER BY id",
                    chunk.map(Long::toString).toTypedArray(),
                ).use { cursor ->
                    while (cursor.moveToNext()) {
                        result.add(StoredEvent(cursor.getLong(0), cursor.getInt(1), cursor.getString(2)))
                    }
                }
        }
        return result
    }

    fun delete(ids: Collection<Long>) {
        if (ids.isEmpty()) return
        database.transaction { db ->
            ids.chunked(MAX_SQL_ARGS).forEach { chunk ->
                val placeholders = chunk.joinToString(",") { "?" }
                db.delete("events", "id IN ($placeholders)", chunk.map(Long::toString).toTypedArray())
            }
        }
        refreshTotals()
    }

    fun clear() {
        database.writableDatabase.delete("events", null, null)
        refreshTotals()
    }

    fun count(): Long = aggregate("SELECT COUNT(*) FROM events")

    fun bytes(): Long = aggregate("SELECT COALESCE(SUM(size), 0) FROM events")

    /** Drops expired rows, then the oldest rows until count and bytes are within the caps. */
    fun enforceCaps(now: Long): Int {
        lastAgeTrimAt.set(now)
        val dropped =
            database.transaction { db ->
                var removed = db.delete("events", "created_at < ?", arrayOf((now - limits.maxAgeMillis).toString()))
                val excessCount = count() - limits.maxCount
                if (excessCount > 0) {
                    removed +=
                        db.delete(
                            "events",
                            "id IN (SELECT id FROM events ORDER BY id LIMIT ?)",
                            arrayOf(excessCount.toString()),
                        )
                }
                val excessBytes = bytes() - limits.maxBytes
                if (excessBytes > 0) removed += dropOldestBytes(excessBytes)
                removed
            }
        refreshTotals()
        return dropped
    }

    private fun dropOldestBytes(excess: Long): Int {
        var freed = 0L
        var lastId = -1L
        database.readableDatabase.rawQuery("SELECT id, size FROM events ORDER BY id", null).use { cursor ->
            while (freed < excess && cursor.moveToNext()) {
                lastId = cursor.getLong(0)
                freed += cursor.getInt(1)
            }
        }
        if (lastId < 0) return 0
        return database.writableDatabase.delete("events", "id <= ?", arrayOf(lastId.toString()))
    }

    private fun refreshTotals() {
        cachedCount.set(count())
        cachedBytes.set(bytes())
    }

    private fun aggregate(sql: String): Long =
        database.readableDatabase.rawQuery(sql, null).use { cursor ->
            if (cursor.moveToFirst()) cursor.getLong(0) else 0L
        }

    companion object {
        private const val UNKNOWN = -1L
        private const val COLUMNS = 3
        private const val ONE_BYTE_LIMIT = 0x80
        private const val TWO_BYTE_LIMIT = 0x800
        private const val BMP_BYTES = 3
        private const val SURROGATE_PAIR_BYTES = 4
        private const val BATCH_HINT = 64
        private const val MAX_SQL_ARGS = 500
        private const val AGE_TRIM_INTERVAL_MILLIS = 60 * 60 * 1000L

        fun utf8Length(text: String): Int {
            var bytes = 0
            var index = 0
            while (index < text.length) {
                val code = text[index].code
                bytes +=
                    when {
                        code < ONE_BYTE_LIMIT -> 1
                        code < TWO_BYTE_LIMIT -> 2
                        Character.isHighSurrogate(text[index]) && index + 1 < text.length &&
                            Character.isLowSurrogate(text[index + 1]) -> {
                            index++
                            SURROGATE_PAIR_BYTES
                        }
                        else -> BMP_BYTES
                    }
                index++
            }
            return bytes
        }
    }
}

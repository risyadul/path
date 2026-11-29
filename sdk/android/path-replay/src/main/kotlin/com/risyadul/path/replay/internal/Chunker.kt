package com.risyadul.path.replay.internal

import androidx.annotation.WorkerThread
import com.risyadul.path.internal.PathLog
import com.risyadul.path.replay.internal.store.ReplayQueue
import com.risyadul.path.replay.internal.store.ReplayState
import com.risyadul.path.replay.internal.wire.ChunkHeader
import com.risyadul.path.replay.internal.wire.ReplayContextInfo
import com.risyadul.path.replay.internal.wire.ReplayEncoder
import com.risyadul.path.replay.internal.wire.ReplayRecord
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.util.zip.GZIPOutputStream

/** The analytics identity a chunk belongs to. */
internal class ReplaySession(
    val sessionId: String,
    val anonymousId: String,
    val userId: String?,
)

/**
 * Groups records into `ReplayChunk`s for one session: a chunk closes at [targetBytes] (about the
 * gzip size, since WebP frames do not compress further), after [maxAgeMillis], on app background
 * and on session change. Each chunk starts with the current viewport. chunk_index starts at 0 per
 * session, increases by one per chunk and is persisted, so a resent chunk replaces itself.
 * A disk error drops the chunk and calls [onDiskError] (never throws). Replay background thread only.
 */
@Suppress("LongParameterList") // Collaborators injected for tests.
@WorkerThread
internal class Chunker(
    private val queue: ReplayQueue,
    private val state: ReplayState,
    private val context: () -> ReplayContextInfo,
    private val stats: ReplayStats,
    private val onChunkStored: () -> Unit,
    private val targetBytes: Int = TARGET_BYTES,
    private val maxAgeMillis: Long = MAX_AGE_MILLIS,
    private val onDiskError: () -> Unit = {},
) {
    private val records = ArrayList<ReplayRecord>()
    private var estimatedBytes = 0
    private var openedAt = 0L
    private var session: ReplaySession? = null
    private var nextIndex = 0L
    private var viewport: ReplayRecord.Viewport? = null

    val currentSessionId: String? get() = session?.sessionId
    val pendingRecords: Int get() = records.size

    /** Switches to [next]; closes the previous session's open chunk first. */
    fun startSession(next: ReplaySession) {
        val current = session
        if (current != null && current.sessionId == next.sessionId) {
            session = next
            return
        }
        close()
        session = next
        nextIndex = state.nextChunkIndex(next.sessionId)
    }

    fun endSession() {
        close()
        session = null
    }

    fun add(record: ReplayRecord) {
        if (session == null) return
        if (record is ReplayRecord.Viewport) {
            if (record.sameSize(viewport)) return
            viewport = record
        }
        val size = record.estimatedBytes
        if (size > MAX_RECORD_BYTES) {
            stats.captureFailures.incrementAndGet()
            return
        }
        if (records.isNotEmpty() && estimatedBytes + size > targetBytes) close()
        if (records.isEmpty()) open(record)
        records.add(record)
        estimatedBytes += size
        if (estimatedBytes >= targetBytes) close()
    }

    /** Closes the open chunk when it is older than the age limit. */
    fun closeIfOlderThan(nowMillis: Long) {
        if (records.isNotEmpty() && nowMillis - openedAt >= maxAgeMillis) close()
    }

    /** Drops the open chunk without storing it (opt-out). */
    fun discard() {
        records.clear()
        estimatedBytes = 0
    }

    /** Encodes, gzips and queues the open chunk, if any. */
    fun close() {
        val current = session ?: return discard()
        if (records.isEmpty()) return
        records.sortBy { it.atMs }
        val header =
            ChunkHeader(
                sessionId = current.sessionId,
                anonymousId = current.anonymousId,
                userId = current.userId,
                chunkIndex = nextIndex,
                startedAtMs = records.first().atMs,
                endedAtMs = records.last().atMs,
                context = context(),
            )
        val encoded = ReplayEncoder.encodeChunk(header, records)
        discard()
        nextIndex++
        if (state.saveNextChunkIndex(current.sessionId, nextIndex)) {
            store(encoded)
        } else {
            // Without a stored index a later process could reuse it and replace this chunk.
            failOnDisk("chunk index")
        }
    }

    private fun store(encoded: ByteArray) {
        if (encoded.size > MAX_RAW_BYTES) {
            stats.chunksDropped.incrementAndGet()
            return
        }
        val dropped =
            try {
                queue.enqueue(gzip(encoded))
            } catch (failure: IOException) {
                failOnDisk(failure.message ?: "chunk")
                return
            }
        stats.chunksWritten.incrementAndGet()
        if (dropped > 0) stats.chunksDropped.addAndGet(dropped.toLong())
        onChunkStored()
    }

    private fun failOnDisk(what: String) {
        stats.chunksDropped.incrementAndGet()
        PathLog.debug("Replay chunk dropped, cannot write $what")
        onDiskError()
    }

    private fun open(first: ReplayRecord) {
        openedAt = first.atMs
        val start = viewport
        if (start != null && first !is ReplayRecord.Viewport) {
            val copy = ReplayRecord.Viewport(first.atMs, start.widthDp, start.heightDp, start.orientation)
            records.add(copy)
            estimatedBytes += copy.estimatedBytes
        }
    }

    private fun gzip(bytes: ByteArray): ByteArray {
        val out = ByteArrayOutputStream(bytes.size / 2 + GZIP_OVERHEAD)
        GZIPOutputStream(out).use { it.write(bytes) }
        return out.toByteArray()
    }

    companion object {
        const val TARGET_BYTES = 60 * 1024
        const val MAX_AGE_MILLIS = 30_000L

        /** The collector's limit for a chunk before compression. */
        const val MAX_RAW_BYTES = 1024 * 1024
        private const val MAX_RECORD_BYTES = MAX_RAW_BYTES - 4 * 1024
        private const val GZIP_OVERHEAD = 64
    }
}

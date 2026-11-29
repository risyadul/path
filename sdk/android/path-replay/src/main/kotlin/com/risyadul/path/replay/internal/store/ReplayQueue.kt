package com.risyadul.path.replay.internal.store

import androidx.annotation.WorkerThread
import java.io.File
import java.io.IOException
import java.util.TreeMap

/** A queued chunk file, already gzip-encoded and ready to POST. */
internal class QueuedChunk(
    val seq: Long,
    val file: File,
) {
    fun read(): ByteArray = file.readBytes()
}

/**
 * Replay's own disk queue: one file per gzip-encoded chunk in [directory]
 * (`noBackupFilesDir/path-replay/queue`), capped at [maxBytes] by dropping the oldest files and
 * at [maxAgeMillis] (7 days, as on iOS) by dropping files written before that.
 * Writes are atomic (temp file + rename). Shared by the replay and upload threads; never touched
 * on the main thread, so its lock is never contended by UI work.
 */
@WorkerThread
internal class ReplayQueue(
    private val directory: File,
    private val maxBytes: Long = MAX_BYTES,
    private val maxAgeMillis: Long = MAX_AGE_MILLIS,
    private val clock: () -> Long = System::currentTimeMillis,
) {
    private val files = TreeMap<Long, File>()
    private var totalBytes = 0L
    private var nextSeq = 0L
    private var isLoaded = false

    @Synchronized
    fun size(): Int {
        load()
        return files.size
    }

    @Synchronized
    fun bytes(): Long {
        load()
        return totalBytes
    }

    /** Stores [gzipped]; returns how many old chunks were dropped to stay under the cap. */
    @Synchronized
    fun enqueue(gzipped: ByteArray): Int {
        load()
        dropExpired()
        if (gzipped.size > maxBytes) return 1
        if (!directory.isDirectory && !directory.mkdirs()) throw IOException("Cannot create replay queue")
        val seq = nextSeq++
        val target = File(directory, "%019d%s".format(seq, SUFFIX))
        val temp = File(directory, target.name + TEMP_SUFFIX)
        temp.writeBytes(gzipped)
        if (!temp.renameTo(target)) {
            temp.delete()
            throw IOException("Cannot store replay chunk")
        }
        files[seq] = target
        totalBytes += gzipped.size
        var dropped = 0
        while (totalBytes > maxBytes && files.size > 1) {
            val oldest = files.pollFirstEntry() ?: break
            totalBytes -= oldest.value.length()
            oldest.value.delete()
            dropped++
        }
        return dropped
    }

    @Synchronized
    fun oldest(): QueuedChunk? {
        load()
        dropExpired()
        val entry = files.firstEntry() ?: return null
        return QueuedChunk(entry.key, entry.value)
    }

    @Synchronized
    fun remove(chunk: QueuedChunk) {
        val file = files.remove(chunk.seq) ?: return
        totalBytes -= file.length()
        file.delete()
    }

    @Synchronized
    fun clear() {
        load()
        files.values.forEach(File::delete)
        files.clear()
        totalBytes = 0L
    }

    private fun load() {
        if (isLoaded) return
        isLoaded = true
        directory.listFiles()?.forEach { file ->
            val name = file.name
            when {
                name.endsWith(TEMP_SUFFIX) -> file.delete()
                name.endsWith(SUFFIX) -> {
                    val seq = name.removeSuffix(SUFFIX).toLongOrNull()
                    if (seq == null) {
                        file.delete()
                    } else {
                        files[seq] = file
                        totalBytes += file.length()
                    }
                }
            }
        }
        nextSeq = (newestSeq() ?: -1L) + 1
    }

    /** Files are written in sequence order, so expired ones are at the head. */
    private fun dropExpired() {
        val cutoff = clock() - maxAgeMillis
        while (true) {
            val oldest = files.firstEntry() ?: return
            if (oldest.value.lastModified() >= cutoff) return
            files.remove(oldest.key)
            totalBytes -= oldest.value.length()
            oldest.value.delete()
        }
    }

    private fun newestSeq(): Long? = files.lastEntry()?.key

    companion object {
        const val MAX_BYTES = 20L * 1024 * 1024
        const val MAX_AGE_MILLIS = 7L * 24 * 60 * 60 * 1000
        private const val SUFFIX = ".pb.gz"
        private const val TEMP_SUFFIX = ".tmp"
    }
}

package com.risyadul.path.replay.internal.store

import androidx.annotation.WorkerThread
import java.io.File
import java.io.IOException

/**
 * Small persisted replay state in `noBackupFilesDir/path-replay`: replay consent (separate from
 * analytics consent, default off) and the next chunk index of the current session, so chunk
 * indexes stay idempotent across process restarts. Replay background thread only.
 */
@WorkerThread
internal class ReplayState(
    private val directory: File,
) {
    fun isOptedIn(): Boolean = read(CONSENT) == "1"

    fun setOptedIn(value: Boolean) {
        write(CONSENT, if (value) "1" else "0")
    }

    /** The next chunk index for [sessionId]: 0 for a session never seen here. */
    fun nextChunkIndex(sessionId: String): Long {
        val stored = read(SESSION) ?: return 0L
        val separator = stored.lastIndexOf(' ')
        if (separator <= 0 || stored.substring(0, separator) != sessionId) return 0L
        return stored.substring(separator + 1).toLongOrNull()?.coerceAtLeast(0L) ?: 0L
    }

    fun saveNextChunkIndex(
        sessionId: String,
        next: Long,
    ) {
        write(SESSION, "$sessionId $next")
    }

    private fun read(name: String): String? {
        val file = File(directory, name)
        return try {
            if (file.isFile) file.readText().trim() else null
        } catch (_: IOException) {
            null
        }
    }

    private fun write(
        name: String,
        value: String,
    ) {
        if (!directory.isDirectory && !directory.mkdirs()) throw IOException("Cannot create replay state")
        val temp = File(directory, "$name.tmp")
        temp.writeText(value)
        if (!temp.renameTo(File(directory, name))) {
            temp.delete()
            throw IOException("Cannot store replay state")
        }
    }

    private companion object {
        const val CONSENT = "consent"
        const val SESSION = "session"
    }
}

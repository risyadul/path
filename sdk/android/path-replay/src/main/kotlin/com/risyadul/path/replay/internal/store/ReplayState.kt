package com.risyadul.path.replay.internal.store

import androidx.annotation.WorkerThread
import java.io.File
import java.io.IOException

/**
 * Small persisted replay state in `noBackupFilesDir/path-replay`: replay consent (separate from
 * analytics consent, default off), the next chunk index of the current session, so chunk indexes
 * stay idempotent across process restarts, and the last over-budget verdict per app build.
 * Writes report failure (a full or broken disk) instead of throwing, so a disk error never trips
 * the SDK-wide kill switch. Replay background thread only.
 */
@WorkerThread
internal class ReplayState(
    private val directory: File,
) {
    fun isOptedIn(): Boolean = read(CONSENT) == "1"

    /** Returns false when the value could not be stored; a failed opt-out still deletes the old consent. */
    fun setOptedIn(value: Boolean): Boolean {
        val isStored = write(CONSENT, if (value) "1" else "0")
        if (!isStored && !value) File(directory, CONSENT).delete()
        return isStored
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
    ): Boolean = write(SESSION, "$sessionId $next")

    /** The reason replay was found too costly for [appBuild], if that happened in the last 7 days. */
    @Suppress("ReturnCount") // Each malformed or stale field is its own early exit.
    fun budgetVerdict(
        appBuild: String,
        nowMillis: Long,
    ): String? {
        val parts = read(BUDGET)?.split('\n') ?: return null
        if (parts.size != VERDICT_FIELDS || parts[0] != appBuild) return null
        val at = parts[1].toLongOrNull() ?: return null
        if (nowMillis < at || nowMillis - at >= VERDICT_TTL_MILLIS) return null
        return parts[2].ifEmpty { null }
    }

    fun saveBudgetVerdict(
        appBuild: String,
        reason: String,
        nowMillis: Long,
    ): Boolean = write(BUDGET, "$appBuild\n$nowMillis\n$reason")

    private fun read(name: String): String? {
        val file = File(directory, name)
        return try {
            if (file.isFile) file.readText().trim() else null
        } catch (_: IOException) {
            null
        }
    }

    @Suppress("SwallowedException") // The caller handles the failure locally; it carries no detail it needs.
    private fun write(
        name: String,
        value: String,
    ): Boolean {
        if (!directory.isDirectory && !directory.mkdirs()) return false
        val temp = File(directory, "$name.tmp")
        val isWritten =
            try {
                temp.writeText(value)
                true
            } catch (_: IOException) {
                false
            }
        if (isWritten && temp.renameTo(File(directory, name))) return true
        temp.delete()
        return false
    }

    private companion object {
        const val CONSENT = "consent"
        const val SESSION = "session"
        const val BUDGET = "budget_verdict"
        const val VERDICT_FIELDS = 3
        const val VERDICT_TTL_MILLIS = 7L * 24 * 60 * 60 * 1000
    }
}

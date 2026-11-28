package com.risyadul.path.internal.store

import android.content.Context
import com.risyadul.path.internal.PathLog
import java.io.File
import java.io.IOException

/**
 * An empty file next to the database that means "opted out". It lives outside SQLite so consent
 * survives a database that cannot be written, cannot be opened or has to be recreated. Touch it
 * only on SDK background threads.
 */
internal class OptOutMarker(
    private val file: File,
) {
    val isPresent: Boolean get() = file.exists()

    /**
     * Best effort and never throws: a marker that cannot be written leaves the opt-out in the
     * database, and a marker that cannot be removed keeps the user opted out at the next start.
     */
    fun set(isPresent: Boolean) {
        val isDone =
            try {
                if (isPresent) file.exists() || file.createNewFile() else !file.exists() || file.delete()
            } catch (_: IOException) {
                false
            } catch (_: SecurityException) {
                false
            }
        if (!isDone) PathLog.debug("Could not update the opt-out marker")
    }

    companion object {
        private const val FILE_NAME = "path-core.opted-out"

        /** Reads the app's no-backup directory, which may create it: background threads only. */
        fun at(context: Context): OptOutMarker = OptOutMarker(File(context.noBackupFilesDir, FILE_NAME))
    }
}

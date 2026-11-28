package com.risyadul.path.internal.store

import android.database.sqlite.SQLiteDatabaseCorruptException
import android.database.sqlite.SQLiteDiskIOException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import java.io.File

@RunWith(RobolectricTestRunner::class)
class PathDatabaseTest {
    private val context = RuntimeEnvironment.getApplication()
    private val file = File(PathDatabase.defaultPath(context))
    private val marker = OptOutMarker.at(context)

    @Test
    fun aFileThatIsNotADatabaseIsRecreatedAndTheMarkerKept() {
        file.writeBytes(ByteArray(8192) { 'x'.code.toByte() })
        marker.set(true)
        val database = PathDatabase(context)

        assertTrue(database.open())
        database.kvPut(mapOf("k" to "v"))

        assertEquals("v", database.kvGet("k"))
        assertTrue(marker.isPresent)
        database.close()
        assertTrue(file.exists())
    }

    @Test
    fun otherOpenErrorsKeepTheFilesForALaterRetry() {
        // A directory where the database should be makes SQLite fail with "cannot open".
        val blocker = File(file, "keep").apply { parentFile?.mkdirs() }
        blocker.writeText("kept")
        val database = PathDatabase(context)

        assertFalse(database.open())
        assertEquals("kept", blocker.readText())

        file.deleteRecursively()
        assertTrue(database.open())
        database.close()
    }

    @Test
    fun corruptionAfterOpenDeletesTheFilesOnCloseButKeepsTheMarker() {
        marker.set(true)
        val database = PathDatabase(context)
        assertTrue(database.open())
        database.kvPut(mapOf("k" to "v"))

        database.noteCorruption()
        database.close()

        assertFalse(file.exists())
        assertFalse(File(file.path + "-wal").exists())
        assertTrue(marker.isPresent)
    }

    @Test
    fun onlyCorruptionCountsAsCorruption() {
        assertTrue(PathDatabase.isCorruption(SQLiteDatabaseCorruptException("malformed")))
        assertTrue(PathDatabase.isCorruption(android.database.sqlite.SQLiteException("file is not a database")))
        assertFalse(PathDatabase.isCorruption(SQLiteDiskIOException("disk I/O error")))
        assertFalse(PathDatabase.isCorruption(IllegalStateException("file is not a database")))
    }
}

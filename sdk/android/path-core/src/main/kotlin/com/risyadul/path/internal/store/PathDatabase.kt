package com.risyadul.path.internal.store

import android.content.ContentValues
import android.content.Context
import android.database.DatabaseErrorHandler
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteDatabaseCorruptException
import android.database.sqlite.SQLiteException
import android.database.sqlite.SQLiteOpenHelper
import com.risyadul.path.internal.PathLog
import java.io.File

/**
 * One SQLite file in the app's no-backup data directory (never the cache directory), holding the
 * event queue and a small key-value table for identity, session and config state. Open it only
 * on SDK background threads.
 *
 * Only corruption (SQLITE_CORRUPT, SQLITE_NOTADB) deletes the files: at [open] the file is
 * recreated; after open the files are deleted when the database closes, so the next launch starts
 * clean. Other files in the directory, such as the [OptOutMarker], stay.
 */
internal class PathDatabase private constructor(
    context: Context,
    private val file: File,
    private val damage: DamageHandler,
) : SQLiteOpenHelper(context, file.path, null, VERSION, damage) {
    constructor(
        context: Context,
        name: String = defaultPath(context),
    ) : this(context, File(name), DamageHandler(File(name)))

    @Volatile
    var isClosed: Boolean = false
        private set

    val isDamaged: Boolean get() = damage.isDamaged

    /**
     * Opens the file on the calling background thread. A file SQLite reports as corrupt or not a
     * database is deleted and recreated. Any other failure (disk I/O, cannot open, full) keeps the
     * files and returns false, so a later call can retry.
     */
    fun open(): Boolean {
        try {
            writableDatabase
        } catch (failure: SQLiteException) {
            if (!isCorruption(failure)) {
                PathLog.debug("Storage unavailable (${failure.javaClass.simpleName}); files kept")
                return false
            }
            PathLog.debug("Recreating a damaged database")
            deleteFiles(file)
            writableDatabase
            // The damage reported while opening is repaired by the new file.
            damage.isDamaged = false
        }
        return true
    }

    /** Called when an operation on the open database reported corruption. */
    fun noteCorruption() {
        damage.isDamaged = true
    }

    /** Runs [block]; a corruption failure marks this database damaged before it is rethrown. */
    inline fun noticingCorruption(block: () -> Unit) {
        try {
            block()
        } catch (failure: SQLiteException) {
            if (isCorruption(failure)) noteCorruption()
            throw failure
        }
    }

    override fun close() {
        isClosed = true
        super.close()
        if (damage.isDamaged) {
            deleteFiles(file)
            PathLog.error("Deleted a damaged Path database")
        }
    }

    override fun onConfigure(db: SQLiteDatabase) {
        db.enableWriteAheadLogging()
    }

    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL(
            "CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, created_at INTEGER NOT NULL, " +
                "size INTEGER NOT NULL, json TEXT NOT NULL)",
        )
        // Covering index: age trims, COUNT(*) and SUM(size) read only index pages, never event JSON.
        db.execSQL("CREATE INDEX events_created_at_size ON events (created_at, size)")
        db.execSQL("CREATE TABLE kv (key TEXT PRIMARY KEY NOT NULL, value TEXT NOT NULL)")
    }

    override fun onUpgrade(
        db: SQLiteDatabase,
        oldVersion: Int,
        newVersion: Int,
    ) {
        // Version 1 is the first schema; future versions migrate here.
    }

    /**
     * Runs [block] in one exclusive transaction on the calling background thread. When [block]
     * fails, that failure is rethrown: SQLite may already have rolled back (SQLITE_FULL does), so
     * the rollback's own "no transaction is active" error must not replace it.
     */
    inline fun <T> transaction(block: (SQLiteDatabase) -> T): T {
        val db = writableDatabase
        db.beginTransaction()
        val result =
            try {
                block(db)
            } catch (
                @Suppress("TooGenericExceptionCaught") failure: Throwable,
            ) {
                runCatching { db.endTransaction() }.exceptionOrNull()?.let(failure::addSuppressed)
                throw failure
            }
        db.setTransactionSuccessful()
        db.endTransaction()
        return result
    }

    fun kvGet(key: String): String? =
        readableDatabase.rawQuery("SELECT value FROM kv WHERE key = ?", arrayOf(key)).use { cursor ->
            if (cursor.moveToFirst()) cursor.getString(0) else null
        }

    /** Writes all entries; a null value removes the key. */
    fun kvPut(entries: Map<String, String?>) {
        transaction { db ->
            for ((key, value) in entries) {
                if (value == null) {
                    db.delete("kv", "key = ?", arrayOf(key))
                } else {
                    val row = ContentValues(2)
                    row.put("key", key)
                    row.put("value", value)
                    db.insertWithOnConflict("kv", null, row, SQLiteDatabase.CONFLICT_REPLACE)
                }
            }
        }
    }

    /** Like SQLite's default handler (close, then delete the files), but remembers the damage. */
    private class DamageHandler(
        private val file: File,
    ) : DatabaseErrorHandler {
        @Volatile
        var isDamaged = false

        override fun onCorruption(db: SQLiteDatabase) {
            // Not open yet: SQLite is opening the file and retries once it is deleted.
            if (db.isOpen) {
                isDamaged = true
                runCatching { db.close() }
            }
            deleteFiles(file)
        }
    }

    companion object {
        private const val VERSION = 1
        private const val FILE_NAME = "path-core.db"

        fun defaultPath(context: Context): String = File(context.noBackupFilesDir, FILE_NAME).absolutePath

        /** SQLITE_CORRUPT or SQLITE_NOTADB: reopening the same file will not help. */
        fun isCorruption(failure: Throwable): Boolean =
            failure is SQLiteDatabaseCorruptException ||
                (failure is SQLiteException && failure.message?.contains(NOT_A_DATABASE, ignoreCase = true) == true)

        /** The database and its journal files; the opt-out marker and other files stay. */
        private fun deleteFiles(file: File) {
            runCatching { SQLiteDatabase.deleteDatabase(file) }
        }

        private const val NOT_A_DATABASE = "file is not a database"
    }
}

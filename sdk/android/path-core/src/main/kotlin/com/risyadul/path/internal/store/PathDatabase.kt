package com.risyadul.path.internal.store

import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper

/**
 * One SQLite file in the app's no-backup data directory (never the cache directory), holding the
 * event queue and a small key-value table for identity, session and config state. Open it only
 * on SDK background threads.
 */
internal class PathDatabase(
    context: Context,
    name: String = defaultPath(context),
) : SQLiteOpenHelper(context, name, null, VERSION) {
    @Volatile
    var isClosed: Boolean = false
        private set

    override fun close() {
        isClosed = true
        super.close()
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

    companion object {
        private const val VERSION = 1
        private const val FILE_NAME = "path-core.db"

        fun defaultPath(context: Context): String = java.io.File(context.noBackupFilesDir, FILE_NAME).absolutePath
    }
}

package com.risyadul.path.internal

import android.content.Context
import android.os.Process
import com.risyadul.path.internal.net.InflightBatch
import com.risyadul.path.internal.store.EventStore
import com.risyadul.path.internal.store.OptOutMarker
import com.risyadul.path.internal.store.PathDatabase
import com.risyadul.path.internal.store.StateStore

/**
 * Opt-out once the worker can no longer take calls (the kill switch tripped or the runtime
 * stopped): the marker first, then whatever the database still accepts. Never throws.
 */
internal object StoppedOptOut {
    private const val THREAD_NAME = "path-opt-out"

    /** Applies the opt-out on the calling background thread. */
    fun apply(
        context: Context,
        database: PathDatabase,
    ) {
        runCatching {
            OptOutMarker.at(context).set(true)
            if (database.isDamaged || !database.open()) return
            val state = StateStore(database)
            state.write(state.optInEntry(false))
            EventStore(database).clear()
            InflightBatch(database).clear()
            PathLog.debug("Opted out after the SDK stopped")
        }
    }

    /**
     * Applies the opt-out on a new short-lived background thread with its own database connection.
     * The caller pays only for starting that thread.
     */
    fun applyInBackground(context: Context) {
        val thread =
            Thread({
                runCatching {
                    Process.setThreadPriority(Process.THREAD_PRIORITY_BACKGROUND)
                    val database = PathDatabase(context)
                    try {
                        apply(context, database)
                    } finally {
                        database.close()
                    }
                }
            }, THREAD_NAME)
        thread.isDaemon = true
        thread.start()
    }
}

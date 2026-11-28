package com.risyadul.path.internal

import android.database.sqlite.SQLiteFullException

internal object Storage {
    /**
     * Runs [block] and drops its work when the device's storage is full. A full disk is the
     * device's state, not an SDK bug, so it must not trip the kill switch; the next call retries.
     */
    inline fun dropWhenFull(block: () -> Unit) {
        try {
            block()
        } catch (_: SQLiteFullException) {
            PathLog.debug("Storage full; call dropped")
        }
    }
}

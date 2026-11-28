package com.risyadul.path.internal

import androidx.annotation.RestrictTo

/**
 * Process-wide kill switch shared by every Path module. The first internal failure trips it and
 * the SDK stays inert for the rest of the process. Reading it is a single volatile load, so
 * capture paths can check it on any thread.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public object KillSwitch {
    @Volatile
    private var trippedBy: Throwable? = null
    private val listeners = java.util.concurrent.CopyOnWriteArrayList<() -> Unit>()

    public val isTripped: Boolean get() = trippedBy != null

    /** Trips the switch once; later failures are ignored. Never throws. */
    public fun trip(cause: Throwable) {
        if (trippedBy != null) return
        trippedBy = cause
        PathLog.error("Path disabled after an internal error", cause)
        listeners.forEach { listener -> runCatching(listener) }
    }

    /** Runs [block] and trips the switch on any throwable instead of letting it reach the app. */
    public inline fun guard(block: () -> Unit) {
        if (isTripped) return
        try {
            block()
        } catch (
            @Suppress("TooGenericExceptionCaught") failure: Throwable,
        ) {
            trip(failure)
        }
    }

    internal fun addListener(listener: () -> Unit) {
        listeners.add(listener)
    }

    internal fun removeListener(listener: () -> Unit) {
        listeners.remove(listener)
    }

    internal fun resetForTest() {
        trippedBy = null
        listeners.clear()
    }
}

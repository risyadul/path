package com.risyadul.path.internal

import androidx.annotation.RestrictTo
import com.risyadul.path.Path

/**
 * Hooks for Path's own benchmarks and tests. Not part of the public API: apps must not call them.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public object PathTestHooks {
    private const val POLL_MILLIS = 1L

    /**
     * Stops the running instance, if any, and waits for its threads to end and its database to
     * close, so the next [Path.init] starts a fresh one. Returns false on timeout.
     */
    public fun shutdown(timeoutMillis: Long): Boolean {
        val current = Path.runtime.getAndSet(null) ?: return true
        current.shutdown()
        return current.awaitStopped(timeoutMillis)
    }

    /** Waits until the worker has taken every queued call. Returns false on timeout. */
    public fun awaitIdle(timeoutMillis: Long): Boolean {
        val current = Path.runtime.get() ?: return true
        val deadline = System.nanoTime() + timeoutMillis * NANOS_PER_MILLI
        while (current.backlog > 0) {
            if (System.nanoTime() > deadline) return false
            Thread.sleep(POLL_MILLIS)
        }
        return true
    }

    private const val NANOS_PER_MILLI = 1_000_000L
}

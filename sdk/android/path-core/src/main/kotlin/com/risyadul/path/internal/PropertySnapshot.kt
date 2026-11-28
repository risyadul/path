package com.risyadul.path.internal

/** Copies app-owned property maps on the caller thread before they cross to the worker. */
internal object PropertySnapshot {
    val EMPTY: Map<String, Any?> = emptyMap()

    /**
     * Returns a private copy holding only String keys (Java callers can pass null or other keys),
     * [EMPTY] for a null or empty map, or null when the map cannot be read because another thread
     * changed it during the copy. The caller drops that one call instead of tripping the kill switch.
     */
    fun of(source: Map<*, *>?): Map<String, Any?>? {
        if (source == null || source.isEmpty()) return EMPTY
        return try {
            val copy = LinkedHashMap<String, Any?>(source.size * 2)
            for ((key, value) in source) if (key is String) copy[key] = value
            copy
        } catch (
            // ConcurrentModificationException, or whatever an app-owned Map implementation throws
            // while another thread mutates it. The map is the app's; the SDK is not broken.
            @Suppress("TooGenericExceptionCaught") failure: RuntimeException,
        ) {
            PathLog.debug("Call dropped: properties changed while being copied (${failure.javaClass.simpleName})")
            null
        }
    }
}

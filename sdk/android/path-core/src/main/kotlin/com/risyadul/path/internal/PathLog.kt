package com.risyadul.path.internal

import android.util.Log
import androidx.annotation.RestrictTo

/**
 * Debug-only logging. Messages must never contain event properties, traits, identities or keys.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public object PathLog {
    private const val TAG = "Path"

    @Volatile
    public var isEnabled: Boolean = false

    public fun debug(message: String) {
        if (isEnabled) runCatching { Log.d(TAG, message) }
    }

    public fun error(
        message: String,
        cause: Throwable? = null,
    ) {
        if (isEnabled) runCatching { Log.e(TAG, message, cause) }
    }
}

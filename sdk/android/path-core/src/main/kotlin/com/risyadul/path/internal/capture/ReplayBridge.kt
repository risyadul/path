package com.risyadul.path.internal.capture

import androidx.annotation.RestrictTo

/**
 * What `path-replay` needs from `path-core`: the upload target, static device facts, the latest
 * remote config body and a stream of recorded analytics events (for the session id, identity,
 * screen changes and replay event markers). `path-core` publishes; replay reads. Every call here
 * is a volatile read or write, or one listener call on the `path-core` worker thread.
 */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public object ReplayBridge {
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public class Target(
        public val endpoint: String,
        public val writeKey: String,
        public val userAgent: String,
    ) {
        override fun toString(): String = "Target(endpoint=$endpoint)"
    }

    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public class Device(
        public val appVersion: String,
        public val appBuild: String,
        public val osVersion: String,
        public val model: String,
        public val sdkName: String,
        public val sdkVersion: String,
    )

    /** One recorded analytics event. [screenSeq] is the screen sequence after the event. */
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    @Suppress("LongParameterList") // Mirrors the event fields replay needs.
    public class RecordedEvent(
        public val at: Long,
        public val eventId: String,
        public val name: String,
        public val type: String,
        public val sessionId: String,
        public val anonymousId: String,
        public val userId: String?,
        public val screenName: String,
        public val screenSeq: Long,
    )

    /** Called on the `path-core` worker thread; implementations must only hand off and return. */
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public interface Listener {
        public fun onEvent(event: RecordedEvent)

        /** The raw `/v1/config` body that path-core is applying (cached or fresh). */
        public fun onConfig(body: String)

        /** `Path.reset()` or `Path.optOut()`: the identity or consent the replay was using is gone. */
        public fun onIdentityCleared()
    }

    @Volatile
    public var target: Target? = null
        private set

    @Volatile
    public var device: Device? = null
        private set

    @Volatile
    public var configBody: String? = null
        private set

    @Volatile
    private var networkTypeProvider: () -> String = { "unknown" }

    @Volatile
    private var listener: Listener? = null

    /** wifi, cellular, ethernet, other (VPN, Bluetooth…), none or unknown (as in event context). */
    public val networkType: String get() = networkTypeProvider()

    public fun setListener(value: Listener?) {
        listener = value
    }

    internal fun attach(
        target: Target,
        device: Device,
        networkType: () -> String,
    ) {
        this.target = target
        this.device = device
        networkTypeProvider = networkType
    }

    internal fun publishConfig(body: String?) {
        if (body == null) return
        configBody = body
        listener?.onConfig(body)
    }

    internal fun publishEvent(event: RecordedEvent) {
        listener?.onEvent(event)
    }

    internal fun publishIdentityCleared() {
        listener?.onIdentityCleared()
    }

    internal val hasListener: Boolean get() = listener != null

    internal fun resetForTest() {
        target = null
        device = null
        configBody = null
        networkTypeProvider = { "unknown" }
        listener = null
    }
}

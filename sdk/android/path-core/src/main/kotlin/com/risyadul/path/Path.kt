package com.risyadul.path

import android.content.Context
import com.risyadul.path.internal.Command
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.PathLog
import com.risyadul.path.internal.PropertySnapshot
import com.risyadul.path.internal.Runtime
import com.risyadul.path.internal.capture.RuntimeHolder
import java.util.concurrent.atomic.AtomicReference

/**
 * Path analytics entry point. Every method is safe to call from any thread, including the main
 * thread: it records the call time, copies the arguments and hands them to the SDK's background
 * thread without disk, network or lock waits. Calls made before [init] are ignored.
 *
 * Users start opted out. Nothing is recorded or sent until [optIn]; the choice is persisted.
 * The SDK never throws into the app. After an internal error it stops working for the rest of
 * the process.
 *
 * Java callers may pass null anywhere: a null name, id or config ignores the call, a null map
 * means no properties, and null or non-String keys are skipped.
 *
 * Event properties are sent as strings. Supported values are [String], [Boolean], [Char], numbers
 * and enums; other values and nulls are skipped. Names and values are cut to 255 characters and
 * at most 254 properties are kept per event.
 */
@Suppress("TooManyFunctions") // One function per public API call.
public object Path {
    internal val runtime: AtomicReference<Runtime?> get() = RuntimeHolder.ref

    /**
     * Starts the SDK once per process. Later calls are ignored, and so are null arguments and an
     * invalid config. Main-thread cost is under 2 ms.
     */
    @JvmStatic
    public fun init(
        context: Context?,
        config: PathConfig?,
    ) {
        KillSwitch.guard {
            if (config?.debugLogging == true) PathLog.isEnabled = true
            when {
                context == null || config == null -> ignored("Path.init")
                runtime.get() != null -> Unit
                !config.isValid -> PathLog.error("Path.init ignored: invalid write key or endpoint")
                else -> {
                    val created = Runtime(context.applicationContext ?: context, config)
                    if (runtime.compareAndSet(null, created)) created.start()
                }
            }
        }
    }

    /** Records a custom event. A null [event] is ignored. */
    @JvmStatic
    @JvmOverloads
    public fun track(
        event: String?,
        properties: Map<String, Any?>? = null,
    ) {
        submit {
            val copy = PropertySnapshot.of(properties)
            if (event == null || copy == null) ignored("Path.track") else Command.Track(now(), event, copy)
        }
    }

    /** Records a screen view and makes [name] the current screen for later events. A null [name] is ignored. */
    @JvmStatic
    @JvmOverloads
    public fun screen(
        name: String?,
        properties: Map<String, Any?>? = null,
    ) {
        submit {
            val copy = PropertySnapshot.of(properties)
            if (name == null || copy == null) ignored("Path.screen") else Command.Screen(now(), name, copy)
        }
    }

    /**
     * Sets the user id carried by later events and records an `$identify` event with [traits].
     * Identifying a different user than the current one first acts like [reset] (new anonymous
     * id, device id and session, no super properties), keeping consent. A null [userId] is ignored.
     */
    @JvmStatic
    @JvmOverloads
    public fun identify(
        userId: String?,
        traits: Map<String, Any?>? = null,
    ) {
        submit {
            val copy = PropertySnapshot.of(traits)
            if (userId == null || copy == null) ignored("Path.identify") else Command.Identify(now(), userId, copy)
        }
    }

    /**
     * Records an `$alias` event linking [previousId] to [userId]. [previousId] defaults to the
     * current user id, or the anonymous id before [identify]. The current identity is unchanged.
     * A null [userId] is ignored.
     */
    @JvmStatic
    @JvmOverloads
    public fun alias(
        userId: String?,
        previousId: String? = null,
    ) {
        submit { if (userId == null) ignored("Path.alias") else Command.Alias(now(), userId, previousId) }
    }

    /** Clears the user id and super properties and starts a new anonymous id, device id and session. */
    @JvmStatic
    public fun reset() {
        submit { Command.Reset }
    }

    /**
     * Adds super properties sent with every later `track`, `screen` and autocaptured event.
     * Persisted. Null is ignored.
     */
    @JvmStatic
    public fun register(superProperties: Map<String, Any?>?) {
        submit {
            val copy = superProperties?.let(PropertySnapshot::of)
            if (copy == null) ignored("Path.register") else Command.Register(copy)
        }
    }

    /** Removes one super property. Null is ignored. */
    @JvmStatic
    public fun unregister(name: String?) {
        submit { if (name == null) ignored("Path.unregister") else Command.Unregister(name) }
    }

    /** Allows recording and uploads. The choice is persisted across launches. */
    @JvmStatic
    public fun optIn() {
        submit { Command.OptIn }
    }

    /**
     * Stops recording and uploads, and deletes events still waiting on the device. Persisted.
     * It still works after an internal error disabled the SDK (best effort).
     */
    @JvmStatic
    public fun optOut() {
        if (KillSwitch.isTripped) {
            runCatching { runtime.get()?.optOutAfterKillSwitch() }
            return
        }
        submit { Command.OptOut }
    }

    /** Uploads queued events now, unless the server asked the SDK to back off. */
    @JvmStatic
    public fun flush() {
        submit { Command.Flush }
    }

    /** Turns Logcat diagnostics on or off. Logs never include properties, traits or keys. */
    @JvmStatic
    public fun setDebugLogging(enabled: Boolean) {
        PathLog.isEnabled = enabled
    }

    /** Builds the command inside the kill-switch guard; a null command drops the call. */
    private inline fun submit(command: () -> Command?) {
        KillSwitch.guard {
            val current = runtime.get() ?: return
            current.submit(command() ?: return)
        }
    }

    private fun ignored(call: String): Command? {
        PathLog.debug("$call ignored: null or unreadable argument")
        return null
    }

    private fun now(): Long = System.currentTimeMillis()
}

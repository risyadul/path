package com.risyadul.path.internal.platform

import android.app.Activity
import android.app.Application
import android.os.Bundle
import com.risyadul.path.internal.KillSwitch

/**
 * Reports app foreground/background from a started-activity counter. The first start is
 * foreground and the last stop is background, except a stop caused by a configuration change,
 * whose replacement activity starts right after. Callbacks run on the main thread and only hand
 * a command to the worker. This replaces `ProcessLifecycleOwner`, which pulled in coroutines,
 * App Startup and ProfileInstaller and ran its initializer on the main thread in every process.
 */
@Suppress("TooManyFunctions") // ActivityLifecycleCallbacks requires every callback.
internal class AppLifecycle(
    private val application: Application,
    private val onForegroundChanged: (isForeground: Boolean) -> Unit,
) : Application.ActivityLifecycleCallbacks {
    private var started = 0
    private var isChangingConfigurations = false

    /** Cheap enough for `Path.init` on the main thread: one list insert, no I/O. */
    fun register() {
        application.registerActivityLifecycleCallbacks(this)
    }

    fun unregister() {
        application.unregisterActivityLifecycleCallbacks(this)
    }

    override fun onActivityStarted(activity: Activity) {
        KillSwitch.guard {
            started++
            if (started == 1 && !isChangingConfigurations) onForegroundChanged(true)
            isChangingConfigurations = false
        }
    }

    override fun onActivityStopped(activity: Activity) {
        KillSwitch.guard {
            // A stop without a known start means the activity started before registration.
            started = maxOf(0, started - 1)
            isChangingConfigurations = activity.isChangingConfigurations
            if (started == 0 && !isChangingConfigurations) onForegroundChanged(false)
        }
    }

    override fun onActivityCreated(
        activity: Activity,
        savedInstanceState: Bundle?,
    ) = Unit

    override fun onActivityResumed(activity: Activity) = Unit

    override fun onActivityPaused(activity: Activity) = Unit

    override fun onActivitySaveInstanceState(
        activity: Activity,
        outState: Bundle,
    ) = Unit

    override fun onActivityDestroyed(activity: Activity) = Unit
}

package com.risyadul.path.autocapture.internal

import android.app.Activity
import android.app.Application
import android.os.Bundle
import androidx.annotation.MainThread
import com.risyadul.path.autocapture.PathAutocaptureConfig
import com.risyadul.path.internal.KillSwitch
import java.util.concurrent.CopyOnWriteArrayList

/**
 * Registers lifecycle callbacks and owns the capture components. Construction only allocates;
 * all work happens later in the callbacks, which run after the app's own lifecycle code.
 */
@MainThread
internal class Installation(
    application: Application,
    config: PathAutocaptureConfig,
    resolvers: CopyOnWriteArrayList<TapTargetResolver>,
) : Application.ActivityLifecycleCallbacks {
    val screens: ScreenTracker? = if (config.captureScreens) ScreenTracker() else null
    private val names = ScreenNames(config.screenNamer)
    val recorder = TapRecorder(TapCapturer({ resolvers }, config.captureDeadTaps), ElementBuilder())
    private val windows = if (config.captureTaps) WindowTracker(recorder, config.captureDialogs) else null
    private val fragments =
        OptionalHooks.fragments(application.classLoader, screens, names, windows)

    init {
        application.registerActivityLifecycleCallbacks(this)
    }

    override fun onActivityCreated(
        activity: Activity,
        savedInstanceState: Bundle?,
    ) {
        KillSwitch.guard {
            windows?.track(activity.window)
            fragments?.register(activity)
        }
    }

    override fun onActivityResumed(activity: Activity) {
        KillSwitch.guard {
            windows?.track(activity.window)
            screens?.proposeActivity(activity, names.nameOf(activity))
        }
    }

    override fun onActivityStarted(activity: Activity) = Unit

    override fun onActivityPaused(activity: Activity) = Unit

    override fun onActivityStopped(activity: Activity) = Unit

    override fun onActivitySaveInstanceState(
        activity: Activity,
        outState: Bundle,
    ) = Unit

    override fun onActivityDestroyed(activity: Activity) = Unit
}

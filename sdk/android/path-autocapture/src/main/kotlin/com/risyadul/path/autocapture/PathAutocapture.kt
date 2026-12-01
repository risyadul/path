package com.risyadul.path.autocapture

import android.app.Activity
import android.app.Application
import androidx.annotation.MainThread
import androidx.annotation.RestrictTo
import com.risyadul.path.autocapture.internal.Installation
import com.risyadul.path.autocapture.internal.TapTargetResolver
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.capture.PathCapture
import java.util.concurrent.CopyOnWriteArrayList

/**
 * Records taps and screen views without code changes. Call [install] once in
 * `Application.onCreate`, after `Path.init`. Nothing is recorded until the user opts in through
 * `Path.optIn()`, and remote config or the kill switch stop capture like every other event.
 *
 * Taps are read from each window's `Window.Callback` after the app has handled the touch. On the
 * main thread a tap costs one walk down the touched branch and up its ancestors (no subtree
 * walks, no `setText` hooks), aiming at 0.5 ms. Taps are never skipped for the SDK's main-thread
 * budget; they count toward it, so replay backs off instead. Selectors, names and JSON are built on
 * Path's background thread.
 */
public object PathAutocapture {
    private val resolvers = CopyOnWriteArrayList<TapTargetResolver>()

    @Volatile
    private var installation: Installation? = null

    /** Starts autocapture once per process; later calls are ignored. Main-thread only. */
    @JvmStatic
    @JvmOverloads
    @MainThread
    public fun install(
        application: Application,
        config: PathAutocaptureConfig = PathAutocaptureConfig(),
    ) {
        KillSwitch.guard {
            if (installation == null) installation = Installation(application, config, resolvers)
        }
    }

    /** Lets other Path modules (Compose) resolve taps inside their own views. */
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    public fun addTapTargetResolver(resolver: TapTargetResolver) {
        resolvers.addIfAbsent(resolver)
    }

    /**
     * Records a navigation destination as the current screen of [activity]. With screen capture
     * installed it goes through the same debounce as lifecycle screens and is re-proposed when the
     * Activity resumes; otherwise it is recorded directly. Main-thread only.
     */
    @RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
    @MainThread
    public fun onNavigationScreen(
        activity: Activity?,
        name: String,
    ) {
        KillSwitch.guard {
            val screens = installation?.screens
            when (screens) {
                null -> PathCapture.screen(System.currentTimeMillis(), name)
                else -> screens.onNavigation(activity, name)
            }
        }
    }
}

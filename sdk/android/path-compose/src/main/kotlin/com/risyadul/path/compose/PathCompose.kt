package com.risyadul.path.compose

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import androidx.annotation.MainThread
import androidx.navigation.NavController
import androidx.navigation.NavDestination
import com.risyadul.path.autocapture.PathAutocapture
import com.risyadul.path.compose.internal.ComposeTapResolver
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.PathLog
import java.util.WeakHashMap

/** Names navigation destinations from their route pattern, e.g. `orders/{id}` → `Order Detail`. */
public fun interface PathRouteNamer {
    /** Returns the screen name for [route], or null to use the route pattern itself. */
    public fun nameOf(route: String): String?
}

/**
 * Compose support for Path autocapture. Call [install] after `PathAutocapture.install` so taps in
 * Compose UI resolve to the tapped composable through the semantics tree, and call
 * [trackNavigation] for each `NavController` to record destinations as screens.
 */
public object PathCompose {
    private val tracked = WeakHashMap<NavController, NavController.OnDestinationChangedListener>()

    /** Enables Compose tap capture. Does nothing when the app does not ship Compose UI. */
    @JvmStatic
    public fun install() {
        KillSwitch.guard {
            if (!isPresent(COMPOSE_ROOT)) {
                PathLog.debug("PathCompose.install ignored: Compose UI is not on the classpath")
                return
            }
            PathAutocapture.addTapTargetResolver(resolver)
        }
    }

    /**
     * Records each destination of [navController] as a screen, named by [namer] or by the
     * destination's route pattern (never its argument values), falling back to its label.
     * Calling it again for the same controller does nothing. Main-thread only.
     */
    @JvmStatic
    @JvmOverloads
    @MainThread
    public fun trackNavigation(
        navController: NavController,
        namer: PathRouteNamer? = null,
    ) {
        KillSwitch.guard {
            if (tracked.containsKey(navController)) return
            val listener =
                NavController.OnDestinationChangedListener { controller, destination, _ ->
                    KillSwitch.guard {
                        val name = screenName(destination, namer) ?: return@guard
                        PathAutocapture.onNavigationScreen(controller.context.findActivity(), name)
                    }
                }
            tracked[navController] = listener
            navController.addOnDestinationChangedListener(listener)
        }
    }

    internal fun screenName(
        destination: NavDestination,
        namer: PathRouteNamer?,
    ): String? {
        val route = destination.route
        val name = route?.let { namer?.nameOf(it) ?: it } ?: destination.label?.toString()
        return name?.takeIf { it.isNotBlank() }
    }

    private val resolver by lazy { ComposeTapResolver() }

    private const val COMPOSE_ROOT = "androidx.compose.ui.node.RootForTest"

    private fun isPresent(className: String): Boolean =
        try {
            Class.forName(className, false, PathCompose::class.java.classLoader)
            true
        } catch (_: ClassNotFoundException) {
            false
        } catch (_: LinkageError) {
            false
        }

    private tailrec fun Context.findActivity(): Activity? =
        when (this) {
            is Activity -> this
            is ContextWrapper -> baseContext?.findActivity()
            else -> null
        }
}

package com.risyadul.path.autocapture.internal

import android.app.Activity
import androidx.annotation.MainThread
import androidx.fragment.app.DialogFragment
import androidx.fragment.app.Fragment
import androidx.fragment.app.FragmentActivity
import androidx.fragment.app.FragmentManager
import com.risyadul.path.internal.KillSwitch

/**
 * androidx Fragment integration. The library is `compileOnly`: this class is loaded only after
 * [OptionalHooks] confirms the app ships androidx.fragment. Resumed, shown Fragments with a view that
 * host no other shown Fragment propose their screen name; DialogFragments are overlays, not screens,
 * and only get their window tracked.
 */
@MainThread
internal class FragmentHooks(
    private val screens: ScreenTracker?,
    private val names: ScreenNames,
    private val windows: WindowTracker?,
) : FragmentManager.FragmentLifecycleCallbacks(),
    ActivityHook {
    override fun register(activity: Activity) {
        if (activity is FragmentActivity) {
            activity.supportFragmentManager.registerFragmentLifecycleCallbacks(this, true)
        }
    }

    override fun onFragmentStarted(
        fm: FragmentManager,
        f: Fragment,
    ) {
        KillSwitch.guard {
            if (f is DialogFragment) f.dialog?.window?.let { windows?.track(it) }
        }
    }

    override fun onFragmentResumed(
        fm: FragmentManager,
        f: Fragment,
    ) {
        KillSwitch.guard {
            if (isScreen(f)) screens?.propose(names.nameOf(f) ?: return@guard)
        }
    }

    /**
     * A shown Fragment with a view that does not itself show another one. Headless Fragments
     * (Play services' lifecycle fragment, retained workers) have no view. Hosts such as
     * NavHostFragment report their resume after the Fragment they show, so without this check
     * the host's name would replace the screen's.
     */
    private fun isScreen(f: Fragment): Boolean =
        f !is DialogFragment && isShown(f) && f.childFragmentManager.fragments.none { isShownChild(it) }

    private fun isShownChild(child: Fragment): Boolean = child !is DialogFragment && child.isResumed && isShown(child)

    private fun isShown(f: Fragment): Boolean = !f.isHidden && f.view != null
}

/** Registers per-Activity callbacks of an optional library. */
internal fun interface ActivityHook {
    fun register(activity: Activity)
}

/** Creates hooks for optional libraries without loading their classes when they are absent. */
internal object OptionalHooks {
    private const val FRAGMENT_ACTIVITY = "androidx.fragment.app.FragmentActivity"

    fun fragments(
        loader: ClassLoader?,
        screens: ScreenTracker?,
        names: ScreenNames,
        windows: WindowTracker?,
    ): ActivityHook? = if (isPresent(FRAGMENT_ACTIVITY, loader)) FragmentHooks(screens, names, windows) else null

    private fun isPresent(
        className: String,
        loader: ClassLoader?,
    ): Boolean =
        try {
            Class.forName(className, false, loader)
            true
        } catch (_: ClassNotFoundException) {
            false
        } catch (_: LinkageError) {
            false
        }
}

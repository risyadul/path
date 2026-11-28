package com.risyadul.path.autocapture

import android.view.MotionEvent
import android.view.Window
import androidx.annotation.MainThread
import androidx.annotation.RestrictTo
import com.risyadul.path.internal.KillSwitch
import java.util.WeakHashMap
import java.util.concurrent.CopyOnWriteArrayList

/** Sees every window autocapture wraps and every touch after the app has handled it. Main thread only. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
public interface PathWindowObserver {
    public fun onWindowTracked(window: Window)

    /** Must be cheap and must not throw; the event is recycled after this returns. */
    public fun onTouch(
        window: Window,
        event: MotionEvent,
    )
}

/** Lets other Path modules (replay) reuse autocapture's root-window tracking and touch hook. */
@RestrictTo(RestrictTo.Scope.LIBRARY_GROUP)
@MainThread
public object PathWindows {
    private val observers = CopyOnWriteArrayList<PathWindowObserver>()
    private val tracked = WeakHashMap<Window, Boolean>()

    /** Adds [observer] and replays the windows already tracked. */
    public fun addObserver(observer: PathWindowObserver) {
        if (!observers.addIfAbsent(observer)) return
        tracked.keys.toList().forEach(observer::onWindowTracked)
    }

    public fun removeObserver(observer: PathWindowObserver) {
        observers.remove(observer)
    }

    internal fun onTracked(window: Window) {
        tracked[window] = true
        if (observers.isEmpty()) return
        KillSwitch.guard { observers.forEach { it.onWindowTracked(window) } }
    }

    internal fun onTouch(
        window: Window,
        event: MotionEvent,
    ) {
        if (observers.isEmpty()) return
        KillSwitch.guard { observers.forEach { it.onTouch(window, event) } }
    }
}

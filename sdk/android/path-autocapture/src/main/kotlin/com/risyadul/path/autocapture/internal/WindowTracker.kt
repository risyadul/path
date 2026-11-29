package com.risyadul.path.autocapture.internal

import android.os.Build
import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.ViewConfiguration
import android.view.Window
import android.view.inspector.WindowInspector
import androidx.annotation.MainThread
import androidx.annotation.RequiresApi
import androidx.annotation.VisibleForTesting
import com.risyadul.path.autocapture.PathWindows
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.internal.PathLog
import java.lang.reflect.Field
import java.util.WeakHashMap

/**
 * Wraps the [Window.Callback] of every window it is given, once. Activities and DialogFragments
 * hand their windows in directly. Other dialogs are found on API 29+ with the public
 * [WindowInspector] when a wrapped window loses focus (a dialog took it); their [Window] comes
 * from one hidden DecorView field, read reflectively, and that path turns itself off for the
 * process after its first failure (a DecorView without the field, or any reflection error).
 * Other roots (PopupWindow's PopupDecorView) are skipped without counting as a failure.
 */
@MainThread
internal class WindowTracker(
    private val recorder: TapRecorder,
    private val findDialogs: Boolean,
    private val handler: Handler = Handler(Looper.getMainLooper()),
) {
    private val wrapped = WeakHashMap<Window, TouchCallback>()
    private val seenRoots = WeakHashMap<View, Boolean>()
    private var isScanPosted = false
    private var decorWindowField: Field? = null
    private var isReflectionBroken = false

    @get:VisibleForTesting
    internal val isDialogDiscoveryBroken: Boolean get() = isReflectionBroken
    private val scan =
        Runnable {
            KillSwitch.guard { MainThreadBudget.shared.measure(MAX_SCAN_NANOS) { scanRootViews() } }
        }

    fun track(window: Window) {
        val current = window.callback ?: return
        val existing = wrapped[window]
        if (existing != null && (current === existing || isInChain(current, existing))) return
        if (current is TouchCallback) return
        val gestures = recorder.gesturesFor(ViewConfiguration.get(window.context), ::requestScan)
        val callback = TouchCallback(current, window, gestures)
        window.callback = callback
        wrapped[window] = callback
        window.peekDecorView()?.let { seenRoots[it] = true }
        PathWindows.onTracked(window)
    }

    private fun isInChain(
        current: Window.Callback,
        ours: TouchCallback,
    ): Boolean {
        var callback: Window.Callback? = current
        var depth = 0
        while (callback != null && callback !== ours && depth++ < MAX_CHAIN) {
            callback = (callback as? TouchCallback)?.delegate
        }
        return callback === ours
    }

    private fun requestScan() {
        val canScan = findDialogs && !isReflectionBroken && Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q
        if (!canScan || isScanPosted) return
        isScanPosted = true
        handler.post(scan)
    }

    private fun scanRootViews() {
        isScanPosted = false
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return
        for (root in globalRootViews()) {
            if (seenRoots.put(root, true) != null) continue
            windowOf(root)?.let(::track)
        }
    }

    @RequiresApi(Build.VERSION_CODES.Q)
    private fun globalRootViews(): List<View> = WindowInspector.getGlobalWindowViews()

    /** Reads `DecorView.mWindow`; the first failure disables dialog discovery for the process. */
    @VisibleForTesting
    internal fun windowOf(root: View): Window? {
        if (isReflectionBroken || !root.javaClass.name.endsWith(DECOR_VIEW)) return null
        return try {
            val field = decorWindowField ?: findWindowField(root.javaClass)?.also { decorWindowField = it }
            if (field == null || !field.declaringClass.isInstance(root)) {
                isReflectionBroken = true
                PathLog.debug("Dialog window discovery disabled: no DecorView window field")
                return null
            }
            field.get(root) as? Window
        } catch (
            @Suppress("TooGenericExceptionCaught") failure: Exception,
        ) {
            isReflectionBroken = true
            PathLog.debug("Dialog window discovery disabled: ${failure.javaClass.simpleName}")
            null
        }
    }

    private fun findWindowField(type: Class<*>): Field? {
        var current: Class<*>? = type
        while (current != null && current != View::class.java) {
            try {
                return current.getDeclaredField(WINDOW_FIELD).also { it.isAccessible = true }
            } catch (_: NoSuchFieldException) {
                current = current.superclass
            }
        }
        return null
    }

    private companion object {
        const val MAX_CHAIN = 8
        const val MAX_SCAN_NANOS = 1_000_000L
        const val DECOR_VIEW = ".DecorView"
        const val WINDOW_FIELD = "mWindow"
    }
}

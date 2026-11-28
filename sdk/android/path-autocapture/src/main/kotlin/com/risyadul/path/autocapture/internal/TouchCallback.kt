package com.risyadul.path.autocapture.internal

import android.annotation.SuppressLint
import android.os.Build
import android.view.ActionMode
import android.view.KeyEvent
import android.view.KeyboardShortcutGroup
import android.view.Menu
import android.view.MenuItem
import android.view.MotionEvent
import android.view.SearchEvent
import android.view.View
import android.view.Window
import android.view.WindowManager
import android.view.accessibility.AccessibilityEvent
import androidx.annotation.RequiresApi
import com.risyadul.path.autocapture.PathWindows

/** Receives touch events and focus changes after the app's own callback has handled them. */
internal interface TouchObserver {
    fun onTouch(
        window: Window,
        action: Int,
        event: MotionEvent,
    )

    fun onFocusLost()
}

/**
 * Wraps a window's [Window.Callback]. Every call goes to the app's callback first, unchanged, and
 * its result and exceptions are passed through; the observer only sees the event afterwards.
 */
@Suppress("TooManyFunctions") // Window.Callback has this many methods.
internal class TouchCallback(
    val delegate: Window.Callback,
    private val window: Window,
    private val observer: TouchObserver,
) : Window.Callback {
    override fun dispatchTouchEvent(event: MotionEvent): Boolean {
        val action = event.actionMasked
        val handled = delegate.dispatchTouchEvent(event)
        observer.onTouch(window, action, event)
        PathWindows.onTouch(window, event)
        return handled
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        delegate.onWindowFocusChanged(hasFocus)
        if (!hasFocus) observer.onFocusLost()
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean = delegate.dispatchKeyEvent(event)

    override fun dispatchKeyShortcutEvent(event: KeyEvent): Boolean = delegate.dispatchKeyShortcutEvent(event)

    override fun dispatchTrackballEvent(event: MotionEvent): Boolean = delegate.dispatchTrackballEvent(event)

    override fun dispatchGenericMotionEvent(event: MotionEvent): Boolean = delegate.dispatchGenericMotionEvent(event)

    override fun dispatchPopulateAccessibilityEvent(event: AccessibilityEvent): Boolean =
        delegate.dispatchPopulateAccessibilityEvent(event)

    override fun onCreatePanelView(featureId: Int): View? = delegate.onCreatePanelView(featureId)

    override fun onCreatePanelMenu(
        featureId: Int,
        menu: Menu,
    ): Boolean = delegate.onCreatePanelMenu(featureId, menu)

    override fun onPreparePanel(
        featureId: Int,
        view: View?,
        menu: Menu,
    ): Boolean = delegate.onPreparePanel(featureId, view, menu)

    override fun onMenuOpened(
        featureId: Int,
        menu: Menu,
    ): Boolean = delegate.onMenuOpened(featureId, menu)

    override fun onMenuItemSelected(
        featureId: Int,
        item: MenuItem,
    ): Boolean = delegate.onMenuItemSelected(featureId, item)

    override fun onWindowAttributesChanged(attrs: WindowManager.LayoutParams) {
        delegate.onWindowAttributesChanged(attrs)
    }

    override fun onContentChanged() {
        delegate.onContentChanged()
    }

    override fun onAttachedToWindow() {
        delegate.onAttachedToWindow()
    }

    override fun onDetachedFromWindow() {
        delegate.onDetachedFromWindow()
    }

    override fun onPanelClosed(
        featureId: Int,
        menu: Menu,
    ) {
        delegate.onPanelClosed(featureId, menu)
    }

    override fun onSearchRequested(): Boolean = delegate.onSearchRequested()

    override fun onSearchRequested(searchEvent: SearchEvent?): Boolean = delegate.onSearchRequested(searchEvent)

    override fun onWindowStartingActionMode(callback: ActionMode.Callback?): ActionMode? =
        delegate.onWindowStartingActionMode(callback)

    override fun onWindowStartingActionMode(
        callback: ActionMode.Callback?,
        type: Int,
    ): ActionMode? = delegate.onWindowStartingActionMode(callback, type)

    override fun onActionModeStarted(mode: ActionMode?) {
        delegate.onActionModeStarted(mode)
    }

    override fun onActionModeFinished(mode: ActionMode?) {
        delegate.onActionModeFinished(mode)
    }

    @RequiresApi(Build.VERSION_CODES.N)
    override fun onProvideKeyboardShortcuts(
        data: MutableList<KeyboardShortcutGroup>?,
        menu: Menu?,
        deviceId: Int,
    ) {
        delegate.onProvideKeyboardShortcuts(data, menu, deviceId)
    }

    @SuppressLint("NewApi") // The framework only calls this on API 26+, where the delegate has it.
    override fun onPointerCaptureChanged(hasCapture: Boolean) {
        delegate.onPointerCaptureChanged(hasCapture)
    }
}

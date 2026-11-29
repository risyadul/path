package com.risyadul.path.autocapture.internal

import android.content.Context
import android.widget.FrameLayout
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner

/** A root view named like the platform DecorView but without its hidden `mWindow` field. */
class DecorView(
    context: Context,
) : FrameLayout(context)

/** A popup root: not a DecorView, so it never counts as a reflection failure. */
class PopupDecorView(
    context: Context,
) : FrameLayout(context)

@RunWith(RobolectricTestRunner::class)
class WindowTrackerTest {
    private val activity = Robolectric.buildActivity(TapTestActivity::class.java).setup().get()
    private val recorder = TapRecorder(TapCapturer({ emptyList() }, true), ElementBuilder(), isRecording = { true })

    @Test
    fun `the decor view's window is read reflectively`() {
        val tracker = WindowTracker(recorder, findDialogs = true)

        assertNull(tracker.windowOf(PopupDecorView(activity)))
        assertFalse(tracker.isDialogDiscoveryBroken)
        assertSame(activity.window, tracker.windowOf(activity.window.decorView))
    }

    @Test
    fun `the first failed lookup turns dialog discovery off for good`() {
        val tracker = WindowTracker(recorder, findDialogs = true)

        assertNull(tracker.windowOf(DecorView(activity)))
        assertTrue(tracker.isDialogDiscoveryBroken)
        assertNull(tracker.windowOf(activity.window.decorView))
    }
}

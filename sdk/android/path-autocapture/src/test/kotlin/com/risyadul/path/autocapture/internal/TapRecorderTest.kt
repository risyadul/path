package com.risyadul.path.autocapture.internal

import android.os.SystemClock
import android.view.MotionEvent
import android.view.ViewConfiguration
import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.internal.NanoClock
import com.risyadul.path.internal.capture.AutocaptureEvent
import com.risyadul.path.internal.capture.CapturePayload
import com.risyadul.path.internal.capture.Interaction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w400dp-h1000dp-mdpi")
class TapRecorderTest {
    private val activity = Robolectric.buildActivity(TapTestActivity::class.java).setup().get()
    private val payloads = ArrayList<CapturePayload>()
    private var isRecording = true
    private var nanos = 0L
    private val budget = MainThreadBudget(2.0, NanoClock { nanos }, Thread::currentThread)
    private val recorder =
        TapRecorder(
            TapCapturer({ emptyList() }, true),
            ElementBuilder(),
            isRecording = { isRecording },
            sink = { _, payload -> payloads.add(payload) },
            budget = { budget },
        )
    private val tracker = WindowTracker(recorder, findDialogs = false).also { it.track(activity.window) }
    private val slop = ViewConfiguration.get(activity).scaledTouchSlop

    @Test
    fun theWrapperForwardsToTheAppFirstAndRecordsOneTap() {
        val y = activity.rowCenterY(1)
        var clicks = 0
        activity.pay.setOnClickListener { clicks++ }

        tap(50f, y)
        org.robolectric.Shadows
            .shadowOf(android.os.Looper.getMainLooper())
            .idle()

        assertEquals(1, clicks)
        assertEquals(1, payloads.size)
        val event = payloads.single().build() as AutocaptureEvent
        assertEquals("Button", event.element.nodes[0].className)
        assertEquals(Interaction.TAP, event.element.interaction)
    }

    @Test
    fun scrollsMultiTouchAndCancelledGesturesAreNotTaps() {
        val y = activity.rowCenterY(1)
        val down = SystemClock.uptimeMillis()
        dispatch(down, down, MotionEvent.ACTION_DOWN, 50f, y)
        dispatch(down, down + 10, MotionEvent.ACTION_MOVE, 50f, y + slop * 3)
        dispatch(down, down + 20, MotionEvent.ACTION_UP, 50f, y + slop * 3)
        dispatch(down + 50, down + 50, MotionEvent.ACTION_DOWN, 50f, y)
        dispatch(down + 50, down + 60, MotionEvent.ACTION_CANCEL, 50f, y)
        dispatch(down + 50, down + 70, MotionEvent.ACTION_UP, 50f, y)

        assertTrue(payloads.isEmpty())
    }

    @Test
    fun holdingPastTheLongPressTimeoutIsALongPress() {
        val down = SystemClock.uptimeMillis()
        val y = activity.rowCenterY(1)
        dispatch(down, down, MotionEvent.ACTION_DOWN, 50f, y)
        dispatch(down, down + ViewConfiguration.getLongPressTimeout() + 10, MotionEvent.ACTION_UP, 50f, y)

        assertEquals(Interaction.LONG_PRESS, (payloads.single().build() as AutocaptureEvent).element.interaction)
    }

    @Test
    fun theSameInputEventIsRecordedOnceEvenThroughTwoWrappers() {
        val inner = activity.window.callback
        activity.window.callback =
            TouchCallback(inner, activity.window, recorder.gesturesFor(ViewConfiguration.get(activity)) {})

        tap(50f, activity.rowCenterY(1))

        assertEquals(1, payloads.size)
    }

    @Test
    fun trackingTheSameWindowTwiceWrapsItOnce() {
        val wrapped = activity.window.callback
        tracker.track(activity.window)

        assertSame(wrapped, activity.window.callback)
        assertSame(activity, (wrapped as TouchCallback).delegate)
    }

    @Test
    fun tapsOnASecureWindowAreRecordedWithoutText() {
        activity.window.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)

        tap(50f, activity.rowCenterY(1))

        val nodes = (payloads.single().build() as AutocaptureEvent).element.nodes
        assertEquals("Button", nodes[0].className)
        assertTrue(nodes.all { it.text == null && it.a11yLabel == null })
    }

    @Test
    fun nothingIsCapturedWhileNotRecording() {
        isRecording = false
        tap(50f, activity.rowCenterY(1))

        assertTrue(payloads.isEmpty())
    }

    @Test
    fun tapsAreStillCapturedWhileTheRollingBudgetIsSpent() {
        budget.measure(1L) { nanos += 30_000_000L }
        assertTrue(budget.isRollingBudgetExceeded())

        tap(50f, activity.rowCenterY(1))

        assertEquals(1, payloads.size)
        assertEquals(1L, recorder.captured)
    }

    private fun tap(
        x: Float,
        y: Float,
    ) {
        val down = SystemClock.uptimeMillis()
        dispatch(down, down, MotionEvent.ACTION_DOWN, x, y)
        dispatch(down, down + 40, MotionEvent.ACTION_UP, x, y)
    }

    private fun dispatch(
        down: Long,
        time: Long,
        action: Int,
        x: Float,
        y: Float,
    ) {
        val event = MotionEvent.obtain(down, time, action, x, y, 0)
        activity.window.callback.dispatchTouchEvent(event)
        event.recycle()
    }
}

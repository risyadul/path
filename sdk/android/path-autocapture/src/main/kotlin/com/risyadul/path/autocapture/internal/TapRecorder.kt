package com.risyadul.path.autocapture.internal

import android.view.MotionEvent
import android.view.ViewConfiguration
import android.view.Window
import android.view.WindowManager
import androidx.annotation.MainThread
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.internal.PathLog
import com.risyadul.path.internal.capture.CapturePayload
import com.risyadul.path.internal.capture.Interaction
import com.risyadul.path.internal.capture.PathCapture

/** Where finished taps go; [PathCapture] in production. */
internal fun interface TapSink {
    fun submit(
        at: Long,
        payload: CapturePayload,
    )
}

/**
 * Turns touch streams into taps. Between ACTION_DOWN and ACTION_UP it only compares numbers; on a
 * tap's ACTION_UP it spends at most one measured capture ([MAX_TAP_NANOS]) on the main thread.
 * When the SDK's rolling main-thread budget is already spent, the tap is skipped and counted.
 * Taps on FLAG_SECURE windows are recorded without any text or labels.
 */
@MainThread
internal class TapRecorder(
    private val capturer: TapCapturer,
    private val builder: ElementBuilder,
    private val isRecording: () -> Boolean = { PathCapture.isRecording },
    private val sink: TapSink = TapSink(PathCapture::submit),
    private val budget: () -> MainThreadBudget = { MainThreadBudget.shared },
    private val clock: () -> Long = System::currentTimeMillis,
) {
    var skippedForBudget: Long = 0
        private set
    var overBudget: Long = 0
        private set
    var captured: Long = 0
        private set

    private var lastDownTime = Long.MIN_VALUE
    private var lastEventTime = Long.MIN_VALUE

    /** Per-window gesture state; created once per wrapped window. */
    inner class Gestures(
        private val touchSlop: Int,
        private val longPressMillis: Long,
        private val onFocusLost: () -> Unit,
    ) : TouchObserver {
        private var downX = 0f
        private var downY = 0f
        private var isCandidate = false

        override fun onTouch(
            window: Window,
            action: Int,
            event: MotionEvent,
        ) {
            KillSwitch.guard {
                when (action) {
                    MotionEvent.ACTION_DOWN -> {
                        downX = event.x
                        downY = event.y
                        isCandidate = event.pointerCount == 1
                    }
                    MotionEvent.ACTION_MOVE -> if (isCandidate && hasMoved(event)) isCandidate = false
                    MotionEvent.ACTION_UP -> {
                        if (isCandidate && !hasMoved(event)) onTap(window, event, interactionOf(event))
                        isCandidate = false
                    }
                    else -> isCandidate = false
                }
            }
        }

        override fun onFocusLost() {
            KillSwitch.guard(onFocusLost)
        }

        private fun hasMoved(event: MotionEvent): Boolean {
            val dx = event.x - downX
            val dy = event.y - downY
            return dx * dx + dy * dy > touchSlop.toFloat() * touchSlop
        }

        private fun interactionOf(event: MotionEvent): Interaction =
            if (event.eventTime - event.downTime >= longPressMillis) Interaction.LONG_PRESS else Interaction.TAP
    }

    fun gesturesFor(
        configuration: ViewConfiguration,
        onFocusLost: () -> Unit,
    ): Gestures = Gestures(configuration.scaledTouchSlop, ViewConfiguration.getLongPressTimeout().toLong(), onFocusLost)

    private fun onTap(
        window: Window,
        event: MotionEvent,
        interaction: Interaction,
    ) {
        // One interaction per input event, even if the window callback was wrapped twice.
        val isRepeat = event.downTime == lastDownTime && event.eventTime == lastEventTime
        lastDownTime = event.downTime
        lastEventTime = event.eventTime
        val root = window.peekDecorView()
        if (isRepeat || root == null || !isRecording()) return
        val meter = budget()
        if (meter.isRollingBudgetExceeded()) {
            skippedForBudget++
            PathLog.debug("Tap skipped: main-thread budget spent ($skippedForBudget skipped)")
            return
        }
        val x = event.x
        val y = event.y
        val isSecure = window.attributes.flags and WindowManager.LayoutParams.FLAG_SECURE != 0
        val report =
            meter.measure(MAX_TAP_NANOS) {
                val tap = capturer.capture(root, x, y, interaction, clock(), event.eventTime, isSecure)
                if (tap != null) {
                    sink.submit(tap.at) { builder.build(tap) }
                    captured++
                }
            }
        if (report.isCallBudgetExceeded) {
            overBudget++
            PathLog.debug("Tap capture took ${report.elapsedNanos} ns ($overBudget over budget)")
        }
    }

    companion object {
        /** Per-tap main-thread budget from docs/PLAN.md §3.2 (0.5 ms). */
        const val MAX_TAP_NANOS = 500_000L
    }
}

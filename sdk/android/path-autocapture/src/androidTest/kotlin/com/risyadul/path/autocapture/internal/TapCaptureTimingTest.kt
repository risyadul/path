package com.risyadul.path.autocapture.internal

import android.content.Context
import android.os.Bundle
import android.os.SystemClock
import android.view.View
import android.view.ViewGroup
import android.widget.Button
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.risyadul.path.internal.capture.Interaction
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Measures the main-thread cost of one tap capture on a real device: a 1080×2400 px tree, 24
 * levels deep with 6 siblings per level (about 150 views), tapped on a labelled button at the
 * bottom. The release gate is p95 ≤ 0.5 ms (docs/PLAN.md §3.2). Results are reported as
 * instrumentation status (`adb shell am instrument -r`) and in Logcat.
 */
@RunWith(AndroidJUnit4::class)
class TapCaptureTimingTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context: Context = instrumentation.targetContext

    @Test
    fun tapCaptureStaysWithinTheMainThreadBudget() {
        val samples = LongArray(SAMPLES)
        val builds = LongArray(SAMPLES)
        instrumentation.runOnMainSync {
            val root = tree()
            val capturer = TapCapturer({ emptyList() }, captureDeadTaps = true)
            val builder = ElementBuilder()
            repeat(WARMUP) { capturer.capture(root, TAP_X, TAP_Y, Interaction.TAP, 0L, 0L) }
            for (i in 0 until SAMPLES) {
                val start = SystemClock.elapsedRealtimeNanos()
                val tap = capturer.capture(root, TAP_X, TAP_Y, Interaction.TAP, 0L, i * GAP_MILLIS)
                samples[i] = SystemClock.elapsedRealtimeNanos() - start
                val buildStart = SystemClock.elapsedRealtimeNanos()
                builder.build(checkNotNull(tap))
                builds[i] = SystemClock.elapsedRealtimeNanos() - buildStart
            }
        }
        samples.sort()
        builds.sort()
        val report =
            "main p50=${samples.p(50)} p95=${samples.p(95)} max=${samples.last()} ns; " +
                "worker build p50=${builds.p(50)} p95=${builds.p(95)} ns"
        android.util.Log.i(TAG, report)
        instrumentation.sendStatus(0, Bundle().apply { putString("path.tapTiming", report) })
        assertTrue(report, samples.p(95) <= MAX_P95_NANOS)
    }

    private fun tree(): View {
        val root = FrameLayout(context)
        var parent: ViewGroup = root
        repeat(DEPTH) { level ->
            val row = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }
            repeat(SIBLINGS - 1) { row.addView(TextView(context).apply { text = "Label $level.$it" }, rowParams()) }
            parent.addView(
                row,
                ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT),
            )
            parent = row
        }
        parent.addView(
            Button(context).apply {
                text = "Book pickup"
            },
            ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0),
        )
        (parent.getChildAt(parent.childCount - 1).layoutParams as LinearLayout.LayoutParams).weight = 1f
        root.measure(
            View.MeasureSpec.makeMeasureSpec(WIDTH, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(HEIGHT, View.MeasureSpec.EXACTLY),
        )
        root.layout(0, 0, WIDTH, HEIGHT)
        return root
    }

    private fun rowParams() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW_HEIGHT)

    private fun LongArray.p(percent: Int): Long = this[((size - 1) * percent) / 100]

    private companion object {
        const val TAG = "PathTapTiming"
        const val SAMPLES = 500
        const val WARMUP = 200
        const val GAP_MILLIS = 2_000L
        const val DEPTH = 24
        const val SIBLINGS = 6
        const val ROW_HEIGHT = 8
        const val WIDTH = 1080
        const val HEIGHT = 2400
        const val TAP_X = 540f
        const val TAP_Y = 2390f
        const val MAX_P95_NANOS = 500_000L
    }
}

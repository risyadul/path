package com.risyadul.path.replay.internal.capture

import android.app.Activity
import android.graphics.drawable.ColorDrawable
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.text.InputType
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.filters.SdkSuppress
import androidx.test.platform.app.InstrumentationRegistry
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.replay.R
import com.risyadul.path.replay.internal.ReplayController
import com.risyadul.path.replay.internal.ReplayHost
import com.risyadul.path.replay.internal.UploadRunner
import com.risyadul.path.replay.internal.net.ReplayResponse
import com.risyadul.path.replay.internal.net.ReplayTarget
import com.risyadul.path.replay.internal.wire.ReplayContextInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import com.risyadul.path.autocapture.R as AutocaptureR

class ReplayTestActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        repeat(ROWS) { row ->
            root.addView(TextView(this).apply { text = "Account balance row $row" })
            root.addView(
                ImageView(this).apply {
                    setImageDrawable(ColorDrawable(0xFF2266AA.toInt()))
                },
                LinearLayout.LayoutParams(200, 40),
            )
        }
        root.addView(
            EditText(this).apply {
                inputType =
                    InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
            },
        )
        setContentView(root)
    }

    private companion object {
        const val ROWS = 12
    }
}

/**
 * Runs one real capture on a device: idle-time mask walk + PixelCopy on the main thread, then
 * masking and WebP encoding on the replay thread. Reports the main-thread time of each capture.
 */
@SdkSuppress(minSdkVersion = 34) // Replay runs on API 34+ only.
@RunWith(AndroidJUnit4::class)
class PixelCopyCaptureTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    private object Host : ReplayHost {
        override val isRecording = true
        override val isKilled = false
        override val networkType = "wifi"
        override val target: ReplayTarget? = null
        override val context = ReplayContextInfo("1", "1", "Android", "", "", "path-android", "test")
    }

    private object NoUploads : UploadRunner {
        override fun execute(task: () -> Unit) = Unit

        override fun schedule(
            delayMillis: Long,
            task: () -> Unit,
        ) = Unit
    }

    @Test
    fun capturesMaskedFramesWithPixelCopy() {
        val thread = HandlerThread("path-replay-test").apply { start() }
        val handler = Handler(thread.looper)
        val dir = File(instrumentation.targetContext.cacheDir, "replay-test-${SystemClock.uptimeMillis()}")
        val controller = ReplayController(dir, Host, handler, NoUploads, { _, _, _ -> ReplayResponse(500, null) })
        val recorder =
            ReplayRecorder(
                controller = controller,
                collector = MaskCollector(MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask)),
                copier = PlatformPixelCopier(handler),
                frameMonitor = FrameMonitor(handler, controller.protection::onCaptureJank),
                pathIdTagKey = AutocaptureR.id.path_element_id,
            )
        controller.hooks = recorder
        controller.start(CONFIG)
        controller.setConsent(true)
        controller.onForeground(true)
        controller.bridgeListener.onEvent(
            ReplayBridge.RecordedEvent(System.currentTimeMillis(), "e1", "Opened", "track", "s-1", "a-1", null, "", 0),
        )
        waitFor { controller.isActive }

        ActivityScenario.launch(ReplayTestActivity::class.java).use { scenario ->
            scenario.onActivity { activity -> recorder.onActivityResumed(activity) }
            instrumentation.waitForIdleSync()
            repeat(CAPTURES) {
                instrumentation.runOnMainSync {
                    // Mark the window dirty the way its OnDrawListener would, then capture on idle.
                    controller.gate.onDraw()
                    recorder.capture()
                }
                waitFor { !controller.gate.isInFlight }
                SystemClock.sleep(GAP_MILLIS)
            }
        }
        val timings = nanos(controller).sorted()
        val stats = controller.stats
        val report =
            "pixelcopy captures=${stats.framesCaptured.get()} unchanged=${stats.framesUnchanged.get()} " +
                "stale=${stats.framesStale.get()} failures=${stats.captureFailures.get()} " +
                "main p50=${timings.p(50)} p95=${timings.p(95)} max=${timings.lastOrNull()} ns"
        android.util.Log.i("PathReplayTiming", report)
        instrumentation.sendStatus(0, Bundle().apply { putString("path.replayPixelCopy", report) })
        assertTrue(report, controller.stats.framesCaptured.get() >= 1)
        assertEquals(report, 0L, controller.stats.captureFailures.get())
        assertTrue(report, timings.p(95) <= 4_000_000L)
        thread.quitSafely()
        dir.deleteRecursively()
    }

    private fun nanos(controller: ReplayController): LongArray {
        var result = LongArray(0)
        instrumentation.runOnMainSync { result = controller.stats.mainThreadNanos() }
        return result
    }

    private fun waitFor(condition: () -> Boolean) {
        val deadline = SystemClock.uptimeMillis() + TIMEOUT_MILLIS
        while (!condition() && SystemClock.uptimeMillis() < deadline) SystemClock.sleep(POLL_MILLIS)
        assertTrue("condition not met in time", condition())
    }

    private fun List<Long>.p(percentile: Int): Long = if (isEmpty()) 0L else this[((size - 1) * percentile) / 100]

    private companion object {
        const val CAPTURES = 20
        const val GAP_MILLIS = 50L
        const val TIMEOUT_MILLIS = 5_000L
        const val POLL_MILLIS = 10L
        const val CONFIG =
            """{"kill_switch":false,"blocked_app_versions":[],"replay":{"enabled":true,"sample_rate":1,"max_fps":5,""" +
                """"quality_wifi":"medium","quality_cellular":"low","cellular_allowed":false},"masking_rules":[]}"""
    }
}

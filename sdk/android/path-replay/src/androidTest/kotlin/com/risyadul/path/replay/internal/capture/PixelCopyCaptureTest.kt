package com.risyadul.path.replay.internal.capture

import android.app.Activity
import android.app.Dialog
import android.graphics.Bitmap
import android.graphics.Rect
import android.graphics.drawable.ColorDrawable
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.text.InputType
import android.view.Gravity
import android.view.PixelCopy
import android.view.View
import android.view.ViewGroup
import android.view.Window
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.filters.SdkSuppress
import androidx.test.platform.app.InstrumentationRegistry
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.replay.R
import com.risyadul.path.replay.internal.ReplayController
import com.risyadul.path.replay.internal.ReplayHost
import com.risyadul.path.replay.internal.UploadRunner
import com.risyadul.path.replay.internal.config.MaskingRules
import com.risyadul.path.replay.internal.net.ReplayResponse
import com.risyadul.path.replay.internal.net.ReplayTarget
import com.risyadul.path.replay.internal.wire.ReplayContextInfo
import org.json.JSONArray
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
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

/** Draws nothing on its own after the first frame (no cursor, no animation). */
class BlankTestActivity : Activity()

/** Redraws about 30 times a second without layout passes, like a playing video or a shimmer. */
class TickingView(
    context: android.content.Context,
) : View(context) {
    private var frame = 0
    private val tick =
        Runnable {
            frame++
            invalidate()
            schedule()
        }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        schedule()
    }

    override fun onDetachedFromWindow() {
        removeCallbacks(tick)
        super.onDetachedFromWindow()
    }

    private fun schedule() {
        postDelayed(tick, TICK_MILLIS)
    }

    override fun onDraw(canvas: android.graphics.Canvas) {
        canvas.drawColor(if (frame % 2 == 0) 0xFFAA2222.toInt() else 0xFF2222AA.toInt())
    }

    private companion object {
        const val TICK_MILLIS = 33L
    }
}

/** A dialog-themed Activity: its window has elevation, so its surface carries insets. */
class DialogTestActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val root = FrameLayout(this)
        root.addView(
            TextView(this).apply {
                text = "Rp 1.250.000"
                setBackgroundColor(SECRET_COLOR)
                setTextColor(SECRET_COLOR)
            },
            FrameLayout.LayoutParams(SECRET_WIDTH, SECRET_HEIGHT, Gravity.END or Gravity.BOTTOM),
        )
        setContentView(root, ViewGroup.LayoutParams(ROOT_SIZE, ROOT_SIZE))
    }

    companion object {
        const val SECRET_COLOR = 0xFF13579B.toInt()
        const val SECRET_WIDTH = 240
        const val SECRET_HEIGHT = 80
        const val ROOT_SIZE = 600
    }
}

/**
 * Runs real captures on a device: idle-time mask walk on the main thread, a PixelCopy request
 * (from main on API 34+, from the replay thread on API 28–33), then masking and WebP encoding on
 * the replay thread. Reports the main-thread time of each capture.
 */
@SdkSuppress(minSdkVersion = 28) // Replay runs on API 28+ only.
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

    private val thread = HandlerThread("path-replay-test").apply { start() }
    private val handler = Handler(thread.looper)
    private val surfaceGuard = SurfaceGuard()
    private val dir = File(instrumentation.targetContext.cacheDir, "replay-test-${SystemClock.uptimeMillis()}")

    @After
    fun tearDown() {
        thread.quitSafely()
        dir.deleteRecursively()
        assertFalse("the kill switch tripped", KillSwitch.isTripped)
    }

    private fun activeRecorder(): Pair<ReplayController, ReplayRecorder> {
        val controller = ReplayController(dir, Host, handler, NoUploads, { _, _, _ -> ReplayResponse(500, null) })
        val recorder =
            ReplayRecorder(
                controller = controller,
                collector = MaskCollector(MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask)),
                copier = PlatformPixelCopier(handler, surfaceGuard),
                surfaceGuard = surfaceGuard,
                frameMonitor = FrameMonitor(handler),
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
        instrumentation.waitForIdleSync()
        return controller to recorder
    }

    @Test
    fun capturesMaskedFramesWithPixelCopy() {
        val (controller, recorder) = activeRecorder()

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
            "pixelcopy api=${Build.VERSION.SDK_INT} captures=${stats.framesCaptured.get()} " +
                "unchanged=${stats.framesUnchanged.get()} stale=${stats.framesStale.get()} " +
                "failures=${stats.captureFailures.get()} " +
                "main p50=${timings.p(50)} p95=${timings.p(95)} max=${timings.lastOrNull()} ns"
        android.util.Log.i("PathReplayTiming", report)
        instrumentation.sendStatus(0, Bundle().apply { putString("path.replayPixelCopy", report) })
        assertTrue(report, controller.stats.framesCaptured.get() >= 1)
        assertEquals(report, 0L, controller.stats.captureFailures.get())
        assertTrue(report, timings.p(95) <= 4_000_000L)
    }

    /**
     * A dialog window has surface insets. The copy must line up with the walk: every pixel of the
     * secret view's colour lies inside a mask rectangle, and the view is where its mask says.
     */
    @Test
    fun dialogPixelsLineUpWithTheirMasks() {
        val copier = PlatformPixelCopier(handler, surfaceGuard, isRequestAsync = false)
        val collector = MaskCollector(MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask))
        val rects = MaskRects()
        ActivityScenario.launch(DialogTestActivity::class.java).use { scenario ->
            instrumentation.waitForIdleSync()
            SystemClock.sleep(SETTLE_MILLIS) // window enter animation
            lateinit var window: Window
            lateinit var bitmap: Bitmap
            instrumentation.runOnMainSync {
                scenario.onActivity { activity ->
                    window = activity.window
                    val decor = window.decorView
                    assertTrue("dialog window has elevation", decor.z > 0f)
                    assertTrue(collector.collect(decor, MaskingRules.parse(JSONArray()), Long.MAX_VALUE, rects))
                    bitmap = Bitmap.createBitmap(decor.width, decor.height, Bitmap.Config.ARGB_8888)
                }
            }
            val done = CountDownLatch(1)
            val result = AtomicReference<Boolean>()
            val source = Rect(0, 0, bitmap.width, bitmap.height)
            assertTrue(
                copier.copy(window, source, bitmap, { true }) { isSuccess ->
                    result.set(isSuccess)
                    done.countDown()
                },
            )
            assertTrue("copy never finished", done.await(TIMEOUT_MILLIS, TimeUnit.MILLISECONDS))
            assertEquals(true, result.get())

            val masks = rects.copy()
            var inside = 0
            var outside = 0
            for (y in 0 until bitmap.height) {
                for (x in 0 until bitmap.width) {
                    if (bitmap.getPixel(x, y) != DialogTestActivity.SECRET_COLOR) continue
                    if (masks.covers(x, y)) inside++ else outside++
                }
            }
            val report = "api=${Build.VERSION.SDK_INT} secret pixels inside masks=$inside outside=$outside"
            android.util.Log.i("PathReplayTiming", report)
            assertEquals(report, 0, outside)
            assertTrue(report, inside >= DialogTestActivity.SECRET_WIDTH * DialogTestActivity.SECRET_HEIGHT / 2)
        }
    }

    /** A dialog dismissed and shown again gets a new ViewTreeObserver; its draws must still count. */
    @Test
    fun aDialogShownAgainKeepsCountingDraws() {
        val (controller, recorder) = activeRecorder()
        ActivityScenario.launch(BlankTestActivity::class.java).use { scenario ->
            lateinit var dialog: Dialog
            lateinit var label: TextView
            instrumentation.runOnMainSync {
                scenario.onActivity { activity ->
                    recorder.onActivityResumed(activity)
                    label = TextView(activity).apply { text = "Saldo" }
                    dialog = Dialog(activity).apply { setContentView(label) }
                    dialog.show()
                    recorder.track(checkNotNull(dialog.window))
                }
            }
            instrumentation.waitForIdleSync()
            instrumentation.runOnMainSync { dialog.dismiss() }
            instrumentation.waitForIdleSync()
            instrumentation.runOnMainSync { dialog.show() }
            instrumentation.waitForIdleSync()
            SystemClock.sleep(SETTLE_MILLIS)

            lateinit var snapshot: CaptureGate.Snapshot
            instrumentation.runOnMainSync { snapshot = controller.gate.beginWalk() }
            SystemClock.sleep(SETTLE_MILLIS)
            assertTrue("nothing else draws meanwhile", controller.gate.isFresh(snapshot))
            instrumentation.runOnMainSync { label.text = "Saldo Rp 1.250.000" }
            instrumentation.waitForIdleSync()
            waitFor { !controller.gate.isFresh(snapshot) }
            instrumentation.runOnMainSync { dialog.dismiss() }
        }
    }

    /**
     * A dialog over an Activity that keeps drawing (a playing video): the dialog's window is the
     * one captured while the Activity's draws keep the gate dirty. Replay must still record it.
     */
    @Test
    fun aDialogOverAnAnimatingActivityIsRecorded() {
        recordAnimatingActivity(withDialog = true)
    }

    /** The control for [aDialogOverAnAnimatingActivityIsRecorded]: the same Activity, no dialog. */
    @Test
    fun anAnimatingActivityIsRecorded() {
        recordAnimatingActivity(withDialog = false)
    }

    private fun recordAnimatingActivity(withDialog: Boolean) {
        val (controller, recorder) = activeRecorder()
        ActivityScenario.launch(BlankTestActivity::class.java).use { scenario ->
            var dialog: Dialog? = null
            instrumentation.runOnMainSync {
                scenario.onActivity { activity ->
                    activity.setContentView(TickingView(activity))
                    recorder.onActivityResumed(activity)
                    if (withDialog) {
                        val shown = Dialog(activity)
                        shown.setContentView(TextView(activity).apply { text = "Mini Pack" })
                        shown.show()
                        recorder.track(checkNotNull(shown.window))
                        dialog = shown
                    }
                }
            }
            SystemClock.sleep(RECORD_MILLIS)
            val report = "api=${Build.VERSION.SDK_INT} dialog=$withDialog ${controller.stats.snapshot()}"
            android.util.Log.i("PathReplayTiming", report)
            instrumentation.runOnMainSync { dialog?.dismiss() }
            assertTrue(report, controller.stats.framesCaptured.get() >= 1)
        }
    }

    /**
     * Once replay stops listening, no listener copy is left behind: draws no longer count. The
     * dialog is tracked before its window is attached, as autocapture does, which is when a
     * floating observer could carry a second copy of the listeners.
     */
    @Test
    fun listenersAreRemovedWhenReplayStops() {
        val (controller, recorder) = activeRecorder()
        ActivityScenario.launch(BlankTestActivity::class.java).use { scenario ->
            lateinit var dialog: Dialog
            lateinit var content: View
            instrumentation.runOnMainSync {
                scenario.onActivity { activity ->
                    recorder.onActivityResumed(activity)
                    dialog = Dialog(activity).apply { setContentView(TextView(activity)) }
                    dialog.show()
                    recorder.track(checkNotNull(dialog.window))
                    content = dialog.findViewById(android.R.id.content)
                }
            }
            instrumentation.waitForIdleSync()
            lateinit var listening: CaptureGate.Snapshot
            instrumentation.runOnMainSync {
                listening = controller.gate.beginWalk()
                content.invalidate()
            }
            waitFor { !controller.gate.isFresh(listening) }

            controller.setConsent(false)
            waitFor { !controller.isActive }
            instrumentation.waitForIdleSync()
            lateinit var stopped: CaptureGate.Snapshot
            instrumentation.runOnMainSync {
                stopped = controller.gate.beginWalk()
                content.invalidate()
                content.requestLayout()
            }
            instrumentation.waitForIdleSync()
            SystemClock.sleep(SETTLE_MILLIS)
            assertTrue("a listener survived the stop", controller.gate.isFresh(stopped))
            instrumentation.runOnMainSync { dialog.dismiss() }
        }
    }

    /** Dialog.hide() keeps the window attached but releases its surface: the default check refuses it. */
    @Test
    fun aHiddenDialogIsNeverRequested() {
        var isRequested = false
        val copier =
            PlatformPixelCopier(handler, surfaceGuard, isRequestAsync = false) { _, _, _, listener, target ->
                isRequested = true
                target.post { listener.onPixelCopyFinished(PixelCopy.SUCCESS) }
            }
        ActivityScenario.launch(BlankTestActivity::class.java).use { scenario ->
            lateinit var dialog: Dialog
            instrumentation.runOnMainSync {
                scenario.onActivity { activity ->
                    dialog = Dialog(activity).apply { setContentView(TextView(activity)) }
                    dialog.show()
                }
            }
            instrumentation.waitForIdleSync()
            instrumentation.runOnMainSync { dialog.hide() }
            instrumentation.waitForIdleSync()
            val window = checkNotNull(dialog.window)
            assertTrue("hide() keeps the window attached", window.decorView.isAttachedToWindow)

            val done = CountDownLatch(1)
            val result = AtomicReference<Boolean>()
            assertTrue(
                copier.copy(
                    window,
                    Rect(0, 0, 10, 10),
                    Bitmap.createBitmap(10, 10, Bitmap.Config.ARGB_8888),
                    { true },
                ) {
                    result.set(it)
                    done.countDown()
                },
            )
            assertTrue("copy never finished", done.await(TIMEOUT_MILLIS, TimeUnit.MILLISECONDS))
            assertEquals(false, result.get())
            assertFalse(isRequested)
            instrumentation.runOnMainSync { dialog.dismiss() }
        }
    }

    /** A request that reaches the replay thread after its window is gone fails; it never crashes. */
    @Test
    fun aCopyQueuedBehindAClosedWindowFailsCleanly() {
        val copier = PlatformPixelCopier(handler, surfaceGuard, isRequestAsync = false)
        val release = CountDownLatch(1)
        val done = CountDownLatch(1)
        val result = AtomicReference<Boolean>()
        // Hold the replay thread so the request runs only after the window is gone.
        handler.post { release.await(TIMEOUT_MILLIS, TimeUnit.MILLISECONDS) }
        val bitmap = Bitmap.createBitmap(100, 100, Bitmap.Config.ARGB_8888)
        try {
            ActivityScenario.launch(ReplayTestActivity::class.java).use { scenario ->
                instrumentation.waitForIdleSync()
                scenario.onActivity { activity ->
                    assertTrue(
                        copier.copy(activity.window, Rect(0, 0, 100, 100), bitmap, { true }) { isSuccess ->
                            result.set(isSuccess)
                            done.countDown()
                        },
                    )
                }
            }
        } finally {
            release.countDown()
        }

        assertTrue("copy never finished", done.await(TIMEOUT_MILLIS, TimeUnit.MILLISECONDS))
        assertEquals(false, result.get())
        bitmap.recycle()
    }

    private fun IntArray.covers(
        x: Int,
        y: Int,
    ): Boolean {
        for (i in indices step 4) {
            if (x >= this[i] && y >= this[i + 1] && x < this[i + 2] && y < this[i + 3]) return true
        }
        return false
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
        const val SETTLE_MILLIS = 600L
        const val RECORD_MILLIS = 4_000L
        const val CONFIG =
            """{"kill_switch":false,"blocked_app_versions":[],"replay":{"enabled":true,"sample_rate":1,"max_fps":5,""" +
                """"quality_wifi":"medium","quality_cellular":"low","cellular_allowed":false},"masking_rules":[]}"""
    }
}

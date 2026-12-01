package com.risyadul.path.replay.internal

import android.app.Activity
import android.app.Dialog
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Rect
import android.os.Handler
import android.os.Looper
import android.view.Gravity
import android.view.View
import android.view.Window
import android.view.WindowManager
import android.widget.FrameLayout
import android.widget.TextView
import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.internal.capture.ReplayBridge
import com.risyadul.path.replay.R
import com.risyadul.path.replay.internal.capture.FrameProcessor
import com.risyadul.path.replay.internal.capture.MaskCollector
import com.risyadul.path.replay.internal.capture.MaskTags
import com.risyadul.path.replay.internal.capture.PixelCopier
import com.risyadul.path.replay.internal.capture.ReplayRecorder
import com.risyadul.path.replay.internal.capture.SurfaceGuard
import com.risyadul.path.replay.internal.net.ReplayResponse
import com.risyadul.path.replay.internal.net.ReplayTarget
import com.risyadul.path.replay.internal.wire.ImageFormat
import com.risyadul.path.replay.internal.wire.ProtoMessage
import com.risyadul.path.replay.internal.wire.ProtoReader
import com.risyadul.path.replay.internal.wire.ReplayContextInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.GraphicsMode
import java.io.File
import java.util.zip.GZIPInputStream
import com.risyadul.path.autocapture.R as AutocaptureR

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ReplayControllerTest {
    @get:Rule
    val folder = TemporaryFolder()

    private class FakeHost : ReplayHost {
        override var isRecording = true
        override var isKilled = false
        override var networkType = "wifi"
        override val target: ReplayTarget? = null
        override var context = ReplayContextInfo("1.0", "1", "Android", "14", "Robo", "path-android", "0.1.0")
    }

    private class FakeUploads : UploadRunner {
        val tasks = ArrayList<() -> Unit>()

        override fun execute(task: () -> Unit) {
            tasks.add(task)
        }

        override fun schedule(
            delayMillis: Long,
            task: () -> Unit,
        ) {
            tasks.add(task)
        }
    }

    private val host = FakeHost()
    private val dir: File by lazy { folder.newFolder("path-replay") }
    private var uptime = 100_000L
    private var now = 1_700_000_000_000L

    private fun controller() =
        ReplayController(
            directory = dir,
            host = host,
            handler = Handler(Looper.getMainLooper()),
            uploads = FakeUploads(),
            transport = { _, _, _ -> ReplayResponse(500, null) },
            clock = { now },
            uptime = { uptime },
        )

    private fun idle() = shadowOf(Looper.getMainLooper()).idle()

    private fun event(
        type: String = "track",
        session: String = "s-1",
        name: String = "Opened",
        at: Long = 1_000L,
    ) = ReplayBridge.RecordedEvent(at, "e-$at", name, type, session, "anon", null, "Home", 1)

    private fun chunks(controller: ReplayController): List<ProtoMessage> {
        val result = ArrayList<ProtoMessage>()
        while (true) {
            val next = controller.queue.oldest() ?: break
            result.add(ProtoReader.parse(GZIPInputStream(next.read().inputStream()).readBytes()))
            controller.queue.remove(next)
        }
        return result
    }

    private fun active(): ReplayController {
        val controller = controller()
        controller.start(CONFIG)
        controller.setConsent(true)
        controller.onForeground(true)
        controller.bridgeListener.onEvent(event())
        idle()
        assertTrue(controller.isActive)
        return controller
    }

    @Test
    fun `replay stays off without replay consent and consent is persisted`() {
        val controller = controller()
        controller.start(CONFIG)
        controller.onForeground(true)
        controller.bridgeListener.onEvent(event())
        idle()
        assertFalse(controller.isActive)

        controller.setConsent(true)
        idle()
        assertTrue(controller.isActive)

        val restarted = controller()
        restarted.start(CONFIG)
        idle()
        assertTrue(restarted.isOptedIn)
    }

    @Test
    fun `consent given before start is applied`() {
        val controller = controller()
        controller.setConsent(true)
        controller.start(CONFIG)
        idle()
        assertTrue(controller.isOptedIn)
    }

    @Test
    fun `analytics opt-out, kill switch, network and remote config stop replay`() {
        val controller = active()
        host.networkType = "cellular"
        controller.onForeground(true)
        idle()
        assertFalse(controller.isActive)

        host.networkType = "wifi"
        controller.bridgeListener.onConfig(CONFIG.replace("\"enabled\":true", "\"enabled\":false"))
        idle()
        assertFalse(controller.isActive)

        controller.bridgeListener.onConfig(CONFIG)
        idle()
        assertTrue(controller.isActive)
        host.isKilled = true
        controller.onForeground(true)
        idle()
        assertFalse(controller.isActive)

        host.isKilled = false
        host.isRecording = false
        controller.onForeground(true)
        idle()
        assertFalse(controller.isActive)
    }

    @Test
    fun `unsampled sessions record nothing`() {
        val controller = controller()
        controller.start(CONFIG.replace("\"sample_rate\":1", "\"sample_rate\":0"))
        controller.setConsent(true)
        controller.onForeground(true)
        controller.bridgeListener.onEvent(event())
        idle()
        assertFalse(controller.isActive)
    }

    @Test
    fun `events become screen and event markers and opt-out deletes them`() {
        val controller = active()
        controller.bridgeListener.onEvent(event(type = "screen", name = "Checkout", at = 2_000L))
        controller.onForeground(false)
        idle()
        val chunk = chunks(controller).single()
        assertEquals("s-1", chunk.string(2))
        val kinds = chunk.messages(9).map { record -> (2..6).first(record::has) }
        assertEquals(listOf(5, 4, 5), kinds)
        assertEquals("Home", chunk.messages(9)[1].message(4)?.string(1))

        controller.onForeground(true)
        controller.bridgeListener.onEvent(event(at = 3_000L))
        controller.onForeground(false)
        idle()
        assertEquals(1, controller.queue.size())
        controller.setConsent(false)
        idle()
        assertEquals(0, controller.queue.size())
        assertFalse(controller.isActive)
    }

    @Test
    fun `a new session restarts chunk indexes`() {
        val controller = active()
        controller.bridgeListener.onEvent(event(session = "s-2", at = 5_000L))
        idle()
        assertTrue(controller.isActive)
        controller.onForeground(false)
        idle()
        val chunk = chunks(controller).last()
        assertEquals("s-2", chunk.string(2))
        assertEquals(0L, chunk.varint(5))
    }

    @Test
    fun `an over-budget verdict lasts for the process and later sessions pay no strikes`() {
        val controller = active()
        repeat(3) { controller.protection.onCaptureOverBudget() }
        idle()
        assertFalse(controller.isActive)
        assertEquals("capture_budget", controller.stats.disabledReason)

        controller.bridgeListener.onEvent(event(session = "s-2", at = 5_000L))
        idle()
        assertFalse(controller.isActive)
        assertTrue(controller.protection.isDisabled)
    }

    private fun restarted(): ReplayController {
        val controller = controller()
        controller.start(CONFIG)
        controller.onForeground(true)
        controller.bridgeListener.onEvent(event(session = "s-9"))
        idle()
        return controller
    }

    @Test
    fun `an over-budget verdict persists for this app build for seven days`() {
        val first = active()
        repeat(3) { first.protection.onRollingBudgetExceeded() }
        idle()
        assertFalse(first.isActive)

        val sameBuild = restarted()
        assertFalse(sameBuild.isActive)
        assertEquals("rolling_budget", sameBuild.stats.disabledReason)

        now += 6L * DAY_MILLIS
        assertFalse(restarted().isActive)

        now += 2L * DAY_MILLIS
        assertTrue(restarted().isActive)
    }

    @Test
    fun `a new app build gets a fresh budget verdict`() {
        val first = active()
        repeat(3) { first.protection.onCaptureOverBudget() }
        idle()
        assertFalse(first.isActive)

        host.context = ReplayContextInfo("1.1", "2", "Android", "14", "Robo", "path-android", "0.1.0")
        assertTrue(restarted().isActive)
    }

    @Test
    fun `a disk error turns replay off for the session without tripping the kill switch`() {
        // A file where the queue directory belongs: every chunk write fails.
        assertTrue(File(dir, ReplayController.QUEUE_DIR).createNewFile())
        val controller = active()
        controller.onForeground(false)
        idle()
        controller.onForeground(true)
        idle()
        assertFalse(com.risyadul.path.internal.KillSwitch.isTripped)
        assertFalse(controller.isActive)
        assertEquals("disk_error", controller.stats.disabledReason)
        assertTrue(controller.stats.chunksDropped.get() > 0)

        controller.bridgeListener.onEvent(event(session = "s-2", at = 5_000L))
        idle()
        assertTrue(controller.isActive)
    }

    @Test
    fun `masking rule fallbacks are counted when config is applied`() {
        val controller = controller()
        val unknownRule = "\"masking_rules\":[{\"match\":{\"x\":\"y\"},\"action\":\"mask\"}]"
        controller.start(CONFIG.replace("\"masking_rules\":[]", unknownRule))
        idle()
        assertEquals(1L, controller.stats.maskingRuleFallback.get())
        assertTrue(controller.rules.isMaskAll)
    }

    private class RecordingCopier(
        private val fill: Int,
        override val isRequestedOffMain: Boolean = false,
        /** Runs between the request and its result, as a draw during a real readback would. */
        private val duringCopy: () -> Unit = {},
    ) : PixelCopier {
        var calls = 0
        var last: Bitmap? = null

        override fun copy(
            window: Window,
            source: Rect,
            bitmap: Bitmap,
            isWanted: () -> Boolean,
            onDone: (isSuccess: Boolean) -> Unit,
        ): Boolean {
            if (!isWanted()) return false
            calls++
            last = bitmap
            bitmap.eraseColor(fill)
            duringCopy()
            onDone(true)
            return true
        }
    }

    private fun recorder(
        controller: ReplayController,
        copier: PixelCopier,
        surfaceGuard: SurfaceGuard = SurfaceGuard(),
    ) = ReplayRecorder(
        controller = controller,
        // A frozen clock: a cold JVM must not push the walk past its 8 ms deadline.
        collector = MaskCollector(MaskTags(AutocaptureR.id.path_mask, R.id.path_unmask)) { 0L },
        copier = copier,
        surfaceGuard = surfaceGuard,
        frameMonitor = null,
        pathIdTagKey = AutocaptureR.id.path_element_id,
        budget = MainThreadBudget(maxWindowPercent = 100.0),
        nanoTime = { 0L },
    )

    /** Robolectric never draws: draw once so the window has no pending changes, as after a real frame. */
    private fun drawn(activity: Activity) {
        val decor = activity.window.decorView
        decor.draw(
            Canvas(
                Bitmap.createBitmap(
                    decor.width.coerceAtLeast(1),
                    decor.height.coerceAtLeast(1),
                    Bitmap.Config.ARGB_8888,
                ),
            ),
        )
    }

    private fun activityWithText(): Activity {
        val activity = Robolectric.buildActivity(Activity::class.java).setup().get()
        val label = TextView(activity).apply { text = "Saldo Rp 1.250.000" }
        val root = FrameLayout(activity)
        root.addView(label, FrameLayout.LayoutParams(300, 100, Gravity.TOP or Gravity.START))
        activity.setContentView(root)
        idle()
        drawn(activity)
        return activity
    }

    @Test
    fun `an idle capture copies the window and masks text before encoding`() {
        val controller = active()
        val activity = activityWithText()
        val copier = RecordingCopier(Color.WHITE)
        val recorder = recorder(controller, copier)
        recorder.onActivityResumed(activity)
        recorder.capture()
        idle()
        assertEquals(1, copier.calls)
        assertEquals(1L, controller.stats.framesCaptured.get())
        val bitmap = checkNotNull(copier.last)
        val content = activity.findViewById<FrameLayout>(android.R.id.content)
        val label = (content.getChildAt(0) as FrameLayout).getChildAt(0)
        val location = IntArray(2).also(label::getLocationInWindow)
        val scale = bitmap.width.toFloat() / activity.window.decorView.width
        val x = ((location[0] + label.width / 2) * scale).toInt()
        val y = ((location[1] + label.height / 2) * scale).toInt()
        assertEquals(FrameProcessor.MASK_COLOR, bitmap.getPixel(x, y))
        assertEquals(Color.WHITE, bitmap.getPixel(bitmap.width - 1, bitmap.height - 1))

        controller.onForeground(false)
        idle()
        val records = chunks(controller).single().messages(9)
        val frame = checkNotNull(records.mapNotNull { it.message(2) }.single())
        assertEquals(ImageFormat.WEBP.toLong(), frame.varint(2))
        val firstFrame = records.indexOfFirst { it.has(2) }
        assertTrue("viewport precedes the frame", records.indexOfFirst { it.has(6) } in 0 until firstFrame)
        assertTrue(bitmap.width <= 360)
    }

    @Test
    fun `a frame drawn over during the copy is kept when a second walk finds the same masks`() {
        val controller = active()
        val activity = activityWithText()
        val copier = RecordingCopier(Color.WHITE, duringCopy = controller.gate::onDraw)
        val recorder = recorder(controller, copier)
        recorder.onActivityResumed(activity)
        recorder.capture()
        idle()

        assertEquals(1L, controller.stats.framesRechecked.get())
        assertEquals(1L, controller.stats.framesCaptured.get())
        assertEquals(0L, controller.stats.framesStale.get())
        assertFalse("the slot is free for the next capture", controller.gate.isInFlight)
    }

    @Test
    fun `a frame drawn over during the copy is dropped when a mask moved`() {
        val controller = active()
        val activity = activityWithText()
        val content = activity.findViewById<FrameLayout>(android.R.id.content)
        val label = (content.getChildAt(0) as FrameLayout).getChildAt(0)
        val copier =
            RecordingCopier(Color.WHITE) {
                label.translationX = 50f
                controller.gate.onDraw()
            }
        val recorder = recorder(controller, copier)
        recorder.onActivityResumed(activity)
        recorder.capture()
        idle()

        assertEquals(1L, controller.stats.framesStale.get())
        assertEquals(0L, controller.stats.framesRechecked.get())
        assertEquals(0L, controller.stats.framesCaptured.get())
        assertFalse(controller.gate.isInFlight)
    }

    @Test
    fun `a frame drawn over during the copy is dropped after a scroll or layout even if the masks match`() {
        val controller = active()
        val activity = activityWithText()
        val copier = RecordingCopier(Color.WHITE, duringCopy = controller.gate::onGeometryChanged)
        val recorder = recorder(controller, copier)
        recorder.onActivityResumed(activity)
        recorder.capture()
        idle()

        assertEquals(1L, controller.stats.framesStale.get())
        assertEquals(0L, controller.stats.framesRechecked.get())
        assertEquals(0L, controller.stats.framesCaptured.get())
    }

    @Test
    fun `a window with changes not drawn yet is not walked and stays dirty`() {
        val controller = active()
        val activity = activityWithText()
        val copier = RecordingCopier(Color.WHITE)
        val recorder = recorder(controller, copier)
        recorder.onActivityResumed(activity)
        recorder.capture()
        idle()
        assertEquals(1, copier.calls)

        activity.findViewById<View>(android.R.id.content).invalidate()
        recorder.capture()
        idle()
        assertEquals("pending changes are not walked", 1, copier.calls)
        assertTrue(controller.gate.isDirty)

        drawn(activity)
        recorder.capture()
        idle()
        assertEquals(2, copier.calls)
    }

    @Test
    fun `a paused activity's window is closed to copies until it resumes`() {
        val controller = active()
        val activity = activityWithText()
        val guard = SurfaceGuard()
        val recorder = recorder(controller, RecordingCopier(Color.WHITE), guard)
        val dialog = Dialog(activity).apply { setContentView(TextView(activity)) }
        dialog.show()
        idle()
        val dialogWindow = checkNotNull(dialog.window)
        recorder.onActivityResumed(activity)
        recorder.track(dialogWindow)
        assertFalse(guard.isClosing(activity.window))
        assertFalse(guard.isClosing(dialogWindow))

        recorder.onActivityPaused(activity)
        assertTrue(guard.isClosing(activity.window))
        assertTrue("its dialogs go with it", guard.isClosing(dialogWindow))

        recorder.onActivityResumed(activity)
        assertFalse(guard.isClosing(activity.window))
        assertFalse(guard.isClosing(dialogWindow))
        dialog.dismiss()
    }

    @Test
    fun `a paused window is skipped only when the copy leaves the main thread`() {
        for (isOffMain in listOf(true, false)) {
            val controller = active()
            val activity = activityWithText()
            val copier = RecordingCopier(Color.WHITE, isRequestedOffMain = isOffMain)
            val recorder = recorder(controller, copier)
            recorder.onActivityResumed(activity)
            recorder.onActivityPaused(activity)

            recorder.capture()
            idle()

            assertEquals("off main = $isOffMain", if (isOffMain) 0 else 1, copier.calls)
            assertEquals(if (isOffMain) 1L else 0L, controller.stats.skippedClosingWindow.get())
        }
    }

    @Test
    fun `secure windows are never copied and leave a placeholder`() {
        val controller = active()
        val activity = activityWithText()
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        val copier = RecordingCopier(Color.WHITE)
        val recorder = recorder(controller, copier)
        recorder.onActivityResumed(activity)
        recorder.capture()
        recorder.capture()
        idle()
        assertEquals(0, copier.calls)
        controller.onForeground(false)
        idle()
        val frames = chunks(controller).single().messages(9).mapNotNull { it.message(2) }
        assertEquals(1, frames.size)
        assertEquals(null, frames.single().bytes(1))
        assertEquals(1L, controller.stats.securePlaceholders.get())
    }

    private fun touch(
        recorder: ReplayRecorder,
        window: Window,
    ) {
        val now = android.os.SystemClock.uptimeMillis()
        for (action in listOf(android.view.MotionEvent.ACTION_DOWN, android.view.MotionEvent.ACTION_UP)) {
            val event = android.view.MotionEvent.obtain(now, now, action, 10f, 10f, 0)
            recorder.onTouch(window, event)
            event.recycle()
        }
    }

    private fun touchRecords(controller: ReplayController): Int {
        controller.onForeground(false)
        idle()
        return chunks(controller).sumOf { chunk -> chunk.messages(9).count { it.has(3) } }
    }

    @Test
    fun `touches on a secure window are never recorded`() {
        val controller = active()
        val activity = activityWithText()
        val recorder = recorder(controller, RecordingCopier(Color.WHITE))
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        touch(recorder, activity.window)
        assertEquals(0, touchRecords(controller))

        controller.onForeground(true)
        idle()
        activity.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
        touch(recorder, activity.window)
        assertEquals(2, touchRecords(controller))
    }

    /** A controller wired to a recorder like PathReplay.install does, with replay consent. */
    private fun wired(): Pair<ReplayController, ReplayRecorder> {
        val controller = controller()
        val recorder = recorder(controller, RecordingCopier(Color.WHITE))
        controller.hooks = recorder
        controller.start(CONFIG)
        controller.setConsent(true)
        controller.onForeground(true)
        controller.bridgeListener.onEvent(event())
        idle()
        return controller to recorder
    }

    /** Whether a global layout reaches the capture gate (the listeners are attached). */
    private fun isListening(
        controller: ReplayController,
        activity: Activity,
    ): Boolean {
        controller.gate.beginWalk()
        activity.window.decorView.viewTreeObserver
            .dispatchOnGlobalLayout()
        idle()
        return controller.gate.isDirty
    }

    @Test
    fun `opting out removes the draw, layout and scroll listeners`() {
        val (controller, recorder) = wired()
        val activity = activityWithText()
        recorder.onActivityResumed(activity)
        idle()
        assertTrue(isListening(controller, activity))

        controller.setConsent(false)
        idle()
        assertFalse(isListening(controller, activity))

        controller.setConsent(true)
        idle()
        assertTrue(isListening(controller, activity))
    }

    @Test
    fun `the kill switch removes the listeners`() {
        val (controller, recorder) = wired()
        val activity = activityWithText()
        recorder.onActivityResumed(activity)
        idle()
        assertTrue(isListening(controller, activity))
        val tripped =
            com.risyadul.path.internal.KillSwitch::class.java
                .getDeclaredField("trippedBy")
                .apply { isAccessible = true }
        try {
            com.risyadul.path.internal.KillSwitch
                .trip(IllegalStateException("test"))
            assertFalse(isListening(controller, activity))
        } finally {
            tripped.set(null, null)
        }
        assertFalse("listeners stay removed", isListening(controller, activity))
    }

    @Test
    fun `nothing is captured while replay is inactive`() {
        val controller = controller()
        controller.start(CONFIG)
        controller.onForeground(true)
        idle()
        val copier = RecordingCopier(Color.WHITE)
        val recorder = recorder(controller, copier)
        val activity = activityWithText()
        recorder.onActivityResumed(activity)
        controller.gate.onDraw()
        recorder.armIdleCapture()
        idle()
        assertEquals(0, copier.calls)
    }

    private companion object {
        const val DAY_MILLIS = 24L * 60 * 60 * 1000
        const val CONFIG =
            """{"kill_switch":false,"blocked_app_versions":[],"replay":{"enabled":true,"sample_rate":1,"max_fps":1,""" +
                """"quality_wifi":"medium","quality_cellular":"low","cellular_allowed":false},"masking_rules":[]}"""
    }
}

package com.risyadul.path.replay.internal.capture

import android.app.Activity
import android.app.Application
import android.graphics.Bitmap
import android.graphics.Rect
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.MessageQueue
import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.ViewTreeObserver
import android.view.Window
import android.view.WindowManager
import androidx.annotation.MainThread
import androidx.annotation.RequiresApi
import com.risyadul.path.autocapture.PathWindowObserver
import com.risyadul.path.internal.KillSwitch
import com.risyadul.path.internal.MainThreadBudget
import com.risyadul.path.replay.internal.RecorderHooks
import com.risyadul.path.replay.internal.ReplayController
import com.risyadul.path.replay.internal.wire.ReplayRecord
import com.risyadul.path.replay.internal.wire.TouchPhase
import java.lang.ref.WeakReference
import java.util.WeakHashMap
import kotlin.math.roundToInt

/**
 * Main-thread half of replay. Per root window it registers draw/layout/scroll listeners that only
 * bump counters in [CaptureGate], and only while the controller says replay could record: they are
 * removed after replay opt-out and, on their next call, once the kill switch has tripped. When the
 * replay thread arms a capture it adds one [MessageQueue.IdleHandler]; on idle it checks the last
 * frame and the shared main-thread budget, walks the tree once for mask rectangles
 * (≤ [MAX_CAPTURE_NANOS], aborting and skipping past it) and requests a PixelCopy through
 * [copier], delivered on the replay thread. FLAG_SECURE windows are never copied. Windows whose
 * surface is about to go (Activity paused, decor detached) are marked in [surfaceGuard] first.
 * Touches come from autocapture's Window.Callback hook, MOVE coalesced to 10 Hz; touches on
 * FLAG_SECURE windows are dropped so a PIN pad cannot be rebuilt from the trail.
 */
@MainThread
@RequiresApi(Build.VERSION_CODES.P)
@Suppress("TooManyFunctions", "LongParameterList")
internal class ReplayRecorder(
    private val controller: ReplayController,
    private val collector: MaskCollector,
    private val copier: PixelCopier,
    private val surfaceGuard: SurfaceGuard,
    private val frameMonitor: FrameMonitor?,
    private val pathIdTagKey: Int?,
    private val budget: MainThreadBudget = MainThreadBudget.shared,
    private val mainHandler: Handler = Handler(Looper.getMainLooper()),
    private val wallClock: () -> Long = System::currentTimeMillis,
    private val nanoTime: () -> Long = System::nanoTime,
) : Application.ActivityLifecycleCallbacks,
    PathWindowObserver,
    RecorderHooks {
    private val gate = controller.gate
    private val windows = WeakHashMap<Window, Boolean>()

    // Weak values: an observer holds app listeners that can reach the decor (the key) and its Activity.
    private val decors = WeakHashMap<View, WeakReference<ViewTreeObserver>>()
    private val watchedDecors = WeakHashMap<View, View.OnAttachStateChangeListener>()
    private var resumed: WeakReference<Window>? = null
    private var started = 0
    private var isIdleArmed = false
    private var lastMoveAt = Long.MIN_VALUE
    private var originX = 0
    private var originY = 0
    private val location = IntArray(2)
    private val rects = MaskRects()
    private var pooled: Bitmap? = null
    private var isListening = false
    private var isDetachPosted = false

    // A tripped kill switch stops every guarded call, so the listeners detach themselves.
    private val drawListener = ViewTreeObserver.OnDrawListener { onTreeChanged(isGeometry = false) }
    private val layoutListener = ViewTreeObserver.OnGlobalLayoutListener { onTreeChanged(isGeometry = true) }
    private val scrollListener = ViewTreeObserver.OnScrollChangedListener { onTreeChanged(isGeometry = true) }

    private val idleHandler =
        MessageQueue.IdleHandler {
            isIdleArmed = false
            KillSwitch.guard(::captureOnIdle)
            false
        }

    // RecorderHooks (called on the replay thread).

    override fun armIdleCapture() {
        mainHandler.post {
            KillSwitch.guard {
                if (!isIdleArmed) {
                    isIdleArmed = true
                    Looper.myQueue().addIdleHandler(idleHandler)
                }
            }
        }
    }

    override fun onActiveChanged(isActive: Boolean) {
        mainHandler.post {
            KillSwitch.guard {
                val monitor = frameMonitor ?: return@guard
                if (isActive) windows.keys.toList().forEach(monitor::attach) else monitor.detachAll()
            }
        }
    }

    override fun setListening(isListening: Boolean) {
        mainHandler.post {
            KillSwitch.guard {
                if (this.isListening == isListening) return@guard
                if (isListening) {
                    this.isListening = true
                    windows.keys.toList().forEach(::track)
                } else {
                    detachListeners()
                }
            }
        }
    }

    // Window tracking.

    override fun onWindowTracked(window: Window) {
        track(window)
    }

    fun track(window: Window) {
        windows[window] = true
        val decor = window.peekDecorView() ?: return
        watch(window, decor)
        // Not yet attached (an Activity resumes before its window is added): the listeners would
        // land on the decor's floating observer, merged into the real one on attach, where
        // onViewAttachedToWindow adds them. Attach there instead, once.
        if (isListening && decor.isAttachedToWindow) attach(window, decor)
    }

    /**
     * Puts the listeners exactly once on the decor's current observer: a window shown again gets
     * a new observer, and adding twice would leave a copy behind after [detachListeners]. Never
     * called inside a draw dispatch (removing a draw listener there throws).
     */
    private fun attach(
        window: Window,
        decor: View,
    ) {
        val observer = decor.viewTreeObserver
        decors[decor]?.get()?.takeIf { it !== observer }?.let(::removeListeners)
        removeListeners(observer)
        observer.addOnDrawListener(drawListener)
        observer.addOnGlobalLayoutListener(layoutListener)
        observer.addOnScrollChangedListener(scrollListener)
        decors[decor] = WeakReference(observer)
        if (controller.isActive) frameMonitor?.attach(window)
        gate.onGeometryChanged()
    }

    private fun removeListeners(observer: ViewTreeObserver) {
        // A dead observer was replaced on attach and took its listeners with it.
        if (!observer.isAlive) return
        observer.removeOnDrawListener(drawListener)
        observer.removeOnGlobalLayoutListener(layoutListener)
        observer.removeOnScrollChangedListener(scrollListener)
    }

    /**
     * Follows the decor's attachment for as long as it lives, listening or not. Detach comes
     * before the platform destroys the surface, so no copy may start for that window any more.
     * Attach again (a dialog shown again) moves the listeners to the new observer; otherwise its
     * draws would go uncounted and a frame drawn after the walk would pass as fresh.
     */
    private fun watch(
        window: Window,
        decor: View,
    ) {
        if (watchedDecors.containsKey(decor)) return
        val target = WeakReference(window)
        val listener =
            object : View.OnAttachStateChangeListener {
                // Not guarded: it must also run after the kill switch has tripped.
                override fun onViewDetachedFromWindow(view: View) {
                    target.get()?.let(surfaceGuard::markClosing)
                }

                override fun onViewAttachedToWindow(view: View) {
                    KillSwitch.guard {
                        val current = target.get() ?: return@guard
                        surfaceGuard.markOpen(current)
                        if (isListening) attach(current, view)
                    }
                }
            }
        decor.addOnAttachStateChangeListener(listener)
        watchedDecors[decor] = listener
        if (!decor.isAttachedToWindow) surfaceGuard.markClosing(window)
    }

    /** A counter bump; once the kill switch has tripped, guarded calls stop, so the listeners detach. */
    private fun onTreeChanged(isGeometry: Boolean) {
        when {
            KillSwitch.isTripped -> postDetach()
            isGeometry -> gate.onGeometryChanged()
            else -> gate.onDraw()
        }
    }

    /** Not guarded: it must also run after the kill switch has tripped. Never inside a draw pass. */
    private fun postDetach() {
        if (isDetachPosted) return
        isDetachPosted = true
        mainHandler.post {
            isDetachPosted = false
            // The kill switch has tripped already: an error here has nowhere else to go.
            runCatching(::detachListeners)
        }
    }

    private fun detachListeners() {
        isListening = false
        for (observer in decors.values) observer.get()?.let(::removeListeners)
        decors.clear()
        frameMonitor?.detachAll()
    }

    /** The window to capture: the focused tracked window, else the resumed Activity's. */
    fun currentWindow(): Window? {
        for (window in windows.keys) {
            val decor = window.peekDecorView() ?: continue
            if (decor.hasWindowFocus() && decor.isShown) return window
        }
        return resumed?.get()
    }

    // Touches.

    override fun onTouch(
        window: Window,
        event: MotionEvent,
    ) {
        if (!controller.isActive || isSecure(window)) return
        val phase =
            when (event.actionMasked) {
                MotionEvent.ACTION_DOWN -> TouchPhase.DOWN
                MotionEvent.ACTION_MOVE -> TouchPhase.MOVE
                MotionEvent.ACTION_UP -> TouchPhase.UP
                MotionEvent.ACTION_CANCEL -> TouchPhase.CANCEL
                else -> return
            }
        if (phase == TouchPhase.MOVE) {
            if (event.eventTime - lastMoveAt < MOVE_INTERVAL_MILLIS) return
            lastMoveAt = event.eventTime
        }
        val density =
            window.context.resources.displayMetrics.density
                .takeIf { it > 0f } ?: 1f
        controller.offerTouch(
            ReplayRecord.Touch(
                atMs = wallClock(),
                phase = phase,
                xDp = (event.rawX - originX) / density,
                yDp = (event.rawY - originY) / density,
                pointerId = event.getPointerId(0),
            ),
        )
    }

    // Capture.

    private fun captureOnIdle() {
        if (!controller.isActive || controller.protection.isDisabled) {
            gate.finish(SystemClock.uptimeMillis())
            return
        }
        val decision = gate.onIdle(frameMonitor?.isLastFrameSlow() == true, budget.isRollingBudgetExceeded())
        when (decision) {
            CaptureGate.IdleDecision.CAPTURE -> capture()
            CaptureGate.IdleDecision.SKIP_SLOW_FRAME -> controller.stats.skippedSlowFrame.incrementAndGet()
            CaptureGate.IdleDecision.SKIP_BUDGET -> controller.stats.skippedBudget.incrementAndGet()
            CaptureGate.IdleDecision.SKIP_CLEAN -> Unit
        }
    }

    /** Main thread, on idle. Returns after handing the copy to the replay thread (or skipping). */
    fun capture() {
        val now = SystemClock.uptimeMillis()
        val window = currentWindow()
        val decor = window?.peekDecorView()?.takeIf(::isCapturable)
        if (window == null || decor == null) {
            gate.abandon(now)
            return
        }
        val density =
            decor.resources.displayMetrics.density
                .takeIf { it > 0f } ?: 1f
        val viewport = viewportOf(decor, density)
        decor.getLocationOnScreen(location)
        originX = location[0]
        originY = location[1]
        if (isSecure(window)) {
            gate.beginWalk()
            controller.onSecureWindow(wallClock(), viewport)
            gate.finish(now)
            return
        }
        walkAndCopy(window, decor, density, viewport, now)
    }

    /**
     * False when the masks could not describe what a copy would show: the window was shown again
     * without its attach callback reaching us (its draws were not counted; listeners move now), or
     * it has changes not drawn yet.
     */
    private fun isReadyToWalk(
        window: Window,
        decor: View,
    ): Boolean {
        if (isListening && decors[decor]?.get() !== decor.viewTreeObserver) {
            attach(window, decor)
            return false
        }
        val isDrawn = !decor.isDirty && !decor.isLayoutRequested
        if (!isDrawn) controller.stats.skippedPendingDraw.incrementAndGet()
        return isDrawn
    }

    private fun isSecure(window: Window): Boolean =
        window.attributes.flags and WindowManager.LayoutParams.FLAG_SECURE != 0

    private fun isCapturable(decor: View): Boolean = decor.isAttachedToWindow && decor.width > 0 && decor.height > 0

    private fun walkAndCopy(
        window: Window,
        decor: View,
        density: Float,
        viewport: ReplayRecord.Viewport,
        now: Long,
    ) {
        if (copier.isRequestedOffMain && surfaceGuard.isClosing(window)) {
            // API 28–33, paused (say, under a permission dialog): its surface may go away; skip.
            controller.stats.skippedClosingWindow.incrementAndGet()
            gate.finish(now)
            return
        }
        if (!isReadyToWalk(window, decor)) {
            gate.abandon(now)
            return
        }
        val snapshot = gate.beginWalk()
        val atMs = wallClock()
        val start = nanoTime()
        frameMonitor?.markCapture(start)
        var isComplete = false
        var isRequested = false
        val report =
            budget.measure(MAX_CAPTURE_NANOS) {
                isComplete = collector.collect(decor, controller.rules, start + MAX_CAPTURE_NANOS, rects, pathIdTagKey)
                if (isComplete && nanoTime() - start < MAX_CAPTURE_NANOS) {
                    isRequested = requestCopy(window, decor, density, viewport, snapshot, atMs)
                }
            }
        val end = nanoTime()
        controller.stats.recordMainThreadNanos(if (report.isMeasured) report.elapsedNanos else end - start)
        frameMonitor?.extendCapture(end)
        if (!isComplete || report.isCallBudgetExceeded) {
            controller.stats.capturesOverBudget.incrementAndGet()
            controller.protection.onCaptureOverBudget()
        }
        if (report.isRollingBudgetExceeded) controller.protection.onRollingBudgetExceeded()
        if (!isRequested) gate.abandon(now)
    }

    private fun requestCopy(
        window: Window,
        decor: View,
        density: Float,
        viewport: ReplayRecord.Viewport,
        snapshot: CaptureGate.Snapshot,
        atMs: Long,
    ): Boolean {
        val quality = controller.quality
        val scale = minOf(1f, quality.maxWidthPx.toFloat() / decor.width, 1f / density)
        val width = (decor.width * scale).roundToInt().coerceAtLeast(1)
        val height = (decor.height * scale).roundToInt().coerceAtLeast(1)
        val bitmap = bitmapOf(width, height)
        val frame = CopiedFrame(atMs, bitmap, rects.copy(), scale, density, quality.webpQuality)
        val source = Rect(0, 0, decor.width, decor.height)
        val isRequested =
            copier.copy(
                window,
                source,
                bitmap,
                isWanted = { gate.isFresh(snapshot) },
                // Below API 34 the readback ends here, on the RenderThread's time: jank until then counts.
                onRequested = { frameMonitor?.extendCapture(nanoTime()) },
            ) { isSuccess ->
                KillSwitch.guard {
                    val finishedAt = SystemClock.uptimeMillis()
                    when {
                        !gate.isFresh(snapshot) -> {
                            controller.stats.framesStale.incrementAndGet()
                            gate.finish(finishedAt)
                        }
                        !isSuccess -> {
                            controller.stats.captureFailures.incrementAndGet()
                            gate.abandon(finishedAt)
                        }
                        else -> {
                            controller.onCopied(frame, viewport)
                            gate.finish(finishedAt)
                        }
                    }
                }
            }
        if (!isRequested) controller.stats.captureFailures.incrementAndGet()
        return isRequested
    }

    /** One pooled bitmap: a single capture is in flight at a time, so main and replay never share it. */
    private fun bitmapOf(
        width: Int,
        height: Int,
    ): Bitmap {
        val current = pooled
        val isReusable = current != null && !current.isRecycled
        if (isReusable && current.width == width && current.height == height) return current
        current?.recycle()
        return Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888).also { pooled = it }
    }

    private fun viewportOf(
        decor: View,
        density: Float,
    ): ReplayRecord.Viewport =
        ReplayRecord.Viewport(
            atMs = wallClock(),
            widthDp = decor.width / density,
            heightDp = decor.height / density,
            orientation = if (decor.width > decor.height) LANDSCAPE else PORTRAIT,
        )

    // Activity lifecycle.

    override fun onActivityCreated(
        activity: Activity,
        savedInstanceState: Bundle?,
    ) = Unit

    override fun onActivityStarted(activity: Activity) {
        KillSwitch.guard {
            if (started++ == 0) controller.onForeground(true)
        }
    }

    override fun onActivityResumed(activity: Activity) {
        KillSwitch.guard {
            val window = activity.window ?: return@guard
            resumed = WeakReference(window)
            track(window)
            windowsOf(activity).forEach(surfaceGuard::markOpen)
        }
    }

    /** Before the stop that releases the window's surface: no copy may start for it from here on. */
    override fun onActivityPaused(activity: Activity) {
        // Not guarded: it must also run after the kill switch has tripped.
        windowsOf(activity).forEach(surfaceGuard::markClosing)
    }

    /** The Activity's window and the tracked windows on its token (its dialogs), whose surfaces go with it. */
    private fun windowsOf(activity: Activity): List<Window> {
        val own = activity.window ?: return emptyList()
        val token = own.attributes.token ?: return listOf(own)
        return listOf(own) + windows.keys.filter { it !== own && it.attributes.token === token }
    }

    override fun onActivityStopped(activity: Activity) {
        KillSwitch.guard {
            started = (started - 1).coerceAtLeast(0)
            if (started == 0) controller.onForeground(false)
        }
    }

    override fun onActivitySaveInstanceState(
        activity: Activity,
        outState: Bundle,
    ) = Unit

    override fun onActivityDestroyed(activity: Activity) = Unit

    companion object {
        /** docs/PLAN.md §3.2: ≤ 4 ms main-thread time per capture. */
        const val MAX_CAPTURE_NANOS = 4_000_000L
        private const val MOVE_INTERVAL_MILLIS = 100L
        private const val PORTRAIT = 0
        private const val LANDSCAPE = 1
    }
}
